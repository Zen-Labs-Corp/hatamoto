package admin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/entitycsv"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/i18n/i18ntest"
)

// pseudoCSVRig is newCSVRig with the pseudo pack as the admin language.
func pseudoCSVRig(t *testing.T) *csvRig {
	t.Helper()
	r := newCSVRig(t)
	pseudoDefault(t, r.rig)
	return r
}

// csvUnchangedImporter leaves every row unchanged except the name "dup", which fails.
type csvUnchangedImporter struct{}

func (csvUnchangedImporter) Import(_ context.Context, _ *uuid.UUID, b entity.ImportBatch) (*entity.ImportResult, error) {
	res := &entity.ImportResult{Items: make([]entity.ImportItemResult, len(b.Items))}
	for i, it := range b.Items {
		if it.Name == "dup" {
			res.Items[i].Err = entity.ErrSlugAlreadyExists
			res.Failed++
			continue
		}
		res.Items[i].Unchanged = true
		res.Unchanged++
	}
	return res, nil
}

// csvFailingImporter makes the engine stop with an error.
type csvFailingImporter struct{}

func (csvFailingImporter) Import(context.Context, *uuid.UUID, entity.ImportBatch) (*entity.ImportResult, error) {
	return nil, errors.New("store is down")
}

// csvMapped uploads content, maps it as csvMapForm does and returns the upload's base path.
func (r *csvRig) csvMapped(t *testing.T, content string) string {
	t.Helper()
	rec := r.upload(t, "recipe", "recipes.csv", content)
	m := csvIDRx.FindStringSubmatch(rec.Header().Get("Location"))
	if m == nil {
		t.Fatalf("upload = %d\n%s", rec.Code, rec.Body)
	}
	base := r.a.adminPath + csvBase + "/" + m[1]
	if rec := r.post(base+"/map", csvMapForm(m[1])); rec.Code != http.StatusSeeOther {
		t.Fatalf("map = %d", rec.Code)
	}
	return base
}

func (r *csvRig) csvBody(t *testing.T, path string) string {
	t.Helper()
	rec := r.do("GET", path, "owner-token", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d\n%s", path, rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// The four wizard pages read the pack, in every shape of the summary and the import button.
func TestCSVImportFollowsUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	pl := pseudoL(t)
	esc := template.HTMLEscapeString
	summary := func(id string, rows, created, updated, unchanged int, failed string) string {
		args := []i18n.Arg{i18n.A("rows", pl.Plural("admin.import.csv_rows", rows)), i18n.A("created", strconv.Itoa(created)),
			i18n.A("updated", strconv.Itoa(updated)), i18n.A("unchanged", strconv.Itoa(unchanged)), i18n.A("failed", failed)}
		return `<p><strong>` + esc(pl.T(id, args...)) + `</strong></p>`
	}
	steps := func(t *testing.T, body string) {
		t.Helper()
		has(t, body, `<ol class="hm-steps" aria-label="`+esc(P("CSV import progress"))+`">`)
		for _, s := range []string{"Upload", "Map columns", "Dry run", "Report"} {
			if !strings.Contains(body, `<span class="hm-steps__label">`+esc(P(s))) {
				t.Errorf("step %q is not in the pack", s)
			}
		}
		if strings.Contains(body, `<span class="hm-steps__label">Upload`) || strings.Contains(body, `<span class="hm-steps__label">Map columns`) {
			t.Error("English step label is left under the pack")
		}
	}
	errorsCard := func(t *testing.T, body string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-errors-title">`, "Rows with an error", `</h2>`)
		has(t, body, `aria-label="`+esc(P("Rows with an error"))+`"`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Rows that cannot be imported, with the reason. The header is row 1.", `</caption>`)
		has(t, body, `<thead><tr><th scope="col">`+esc(P("Row"))+`</th><th scope="col">`+esc(P("Column"))+`</th><th scope="col">`+esc(P("What went wrong"))+`</th></tr></thead>`,
			`data-label="`+esc(P("Column"))+`"`, `data-label="`+esc(P("What went wrong"))+`"`)
	}
	runCard := func(t *testing.T, body, button, note string) {
		t.Helper()
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-run-title">`, "Import", `</h2>`)
		atEsc(t, body, `<p class="hm-muted">`, note, `</p>`)
		has(t, body, `<span>`+esc(P("Back to the mapping"))+`</span></a>`, `<span>`+esc(button)+`</span></button>`)
	}

	t.Run("upload and map", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		body := r.csvBody(t, r.a.adminPath+csvBase+"?type=recipe")
		has(t, body, `<title>`+esc(P("Import a CSV file")))
		atEsc(t, body, `<h1>`, "Import a CSV file", `</h1>`)
		atEsc(t, body, `<p class="hm-muted">`, "Add or update the entries of one content type from a spreadsheet. You see a dry run before anything is stored.", `</p>`)
		steps(t, body)
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-file-title">`, "The file", `</h2>`)
		atEsc(t, body, `<label class="hm-field__label" for="type">`, "Content type", "")
		atEsc(t, body, "", "Every row becomes an entry of this type.", "")
		atEsc(t, body, "", "Up to {mb} MiB and {rows} rows. The first row names the columns. A file exported from Content works as it is.",
			"", i18n.A("mb", strconv.Itoa(entitycsv.MaxFileBytes>>20)), i18n.A("rows", strconv.Itoa(entitycsv.MaxRows)))
		atEsc(t, body, `<span>`, "Upload and map the columns", `</span></button>`)
		atEsc(t, body, `<a class="hm-btn hm-btn--secondary" href="`+r.a.adminPath+`/settings/import"><span>`, "Back", `</span></a>`)
		has(t, body, `<li aria-current="page">`+esc(P("CSV import"))+`</li></ol>`)
		if strings.Contains(body, ">Upload and map the columns<") || strings.Contains(body, ">Import a CSV file<") {
			t.Error("English text is left on the upload page")
		}

		rec := r.upload(t, "recipe", "recipes.csv", csvFile)
		id := csvIDRx.FindStringSubmatch(rec.Header().Get("Location"))[1]
		base := r.a.adminPath + csvBase + "/" + id
		body = r.csvBody(t, base)
		has(t, body, `<title>`+esc(P("Map the columns")))
		atEsc(t, body, `<h1>`, "Map the columns", `</h1>`)
		atEsc(t, body, `<p class="hm-muted">`, "{type} from {file}, {rows} rows. Say what each column means.", `</p>`,
			i18n.A("type", "Recipe"), i18n.A("file", "recipes.csv"), i18n.A("rows", "3"))
		steps(t, body)
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-columns-title">`, "Columns", `</h2>`)
		atEsc(t, body, `<p class="hm-muted">`, "Map one column to Key (it identifies the row, so a second import updates instead of adding; id:... keys from an export update that entry) and one to Name.", `</p>`)
		has(t, body, `<div class="hm-table__scroll" role="region" aria-label="`+esc(P("Columns of the file"))+`"`)
		atEsc(t, body, `<caption class="hm-visually-hidden">`, "Columns of the file with the first rows, and what each column is mapped to", `</caption>`)
		has(t, body, `<thead><tr><th scope="col">`+esc(P("Column"))+`</th><th scope="col">`+esc(P("First rows"))+`</th><th scope="col">`+esc(P("Maps to"))+`</th></tr></thead>`,
			`<td data-label="`+esc(P("First rows"))+`">`, `<td data-label="`+esc(P("Maps to"))+`">`)
		atEsc(t, body, `aria-label="`, "Map {column} to", `"`, i18n.A("column", "sku"))
		for _, o := range []struct{ value, english string }{{"key", "Key"}, {"name", "Name"}, {"slug", "Slug"}, {"status", "Status"},
			{"published_at", "Published at"}, {"locale", "Locale"}, {"parent_key", "Parent key"}, {"ignore", "Ignore this column"}} {
			if !strings.Contains(body, `<option value="`+o.value+`">`+esc(P(o.english))+`</option>`) && !strings.Contains(body, `<option value="`+o.value+`" selected>`+esc(P(o.english))+`</option>`) {
				t.Errorf("option %s is not %q in the pack", o.value, o.english)
			}
		}
		has(t, body, `<option value="attr:minutes">`+escaped("Attribute: {path}", i18n.A("path", "minutes"))+`</option>`)
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-status-title">`, "Status", `</h2>`)
		atEsc(t, body, "", "Status of new rows without a Status value", "")
		atEsc(t, body, "", "New rows are drafts unless the file says otherwise. A row that is already stored keeps its status. A draft is not visible on the site.", "")
		for _, s := range []struct{ value, english string }{{"draft", "Draft"}, {"published", "Published"}, {"scheduled", "Scheduled"}, {"archived", "Archived"}} {
			has(t, body, `<option value="`+s.value+`"`)
			if !strings.Contains(body, `>`+esc(P(s.english))+`</option>`) {
				t.Errorf("status %s is not %q in the pack", s.value, s.english)
			}
		}
		atEsc(t, body, `<span>`, "Check the file", `</span></button>`)
		// The data stays: the header and sample cells are the file's.
		has(t, body, `>sku</th>`, "Pie")
		has(t, body, `<li><a href="`+r.a.adminPath+csvBase+`">`+esc(P("CSV import"))+`</a></li><li aria-current="page">`+esc(P("Map the columns"))+`</li></ol>`)
		if strings.Contains(body, ">Check the file<") || strings.Contains(body, ">Map the columns<") || strings.Contains(body, `aria-label="Map sku to"`) {
			t.Error("English text is left on the map page")
		}
	})

	t.Run("dry run and report", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		base := r.csvMapped(t, csvFile)
		body := r.csvBody(t, base+"/dry-run")
		has(t, body, `<title>`+esc(P("Dry run")))
		atEsc(t, body, `<h1>`, "Dry run", `</h1>`)
		atEsc(t, body, `<p class="hm-muted">`, "{type} from {file}. Nothing has been stored yet.", `</p>`, i18n.A("type", "recipe"), i18n.A("file", "recipes.csv"))
		steps(t, body)
		has(t, body, summary("admin.import.csv_summary_dry", 3, 1, 0, 0, pl.Plural("admin.import.csv_have_errors", 2)))
		errorsCard(t, body)
		runCard(t, body, pl.Plural("admin.import.csv_import_rows", 1), "Rows with an error are skipped; the others are stored. Running the same file again updates them.")
		if strings.Contains(body, ">Rows with an error<") || strings.Contains(body, ">Back to the mapping<") || strings.Contains(body, "Import 1 row") {
			t.Error("English text is left on the dry-run page")
		}

		if rec := r.post(base+"/run", url.Values{}); rec.Code != http.StatusSeeOther {
			t.Fatalf("run = %d", rec.Code)
		}
		body = r.csvBody(t, base+"/report")
		has(t, body, `<title>`+esc(P("CSV import report")))
		atEsc(t, body, `<h1>`, "CSV import report", `</h1>`)
		atEsc(t, body, `<p class="hm-muted">`, "{type} from {file}.", `</p>`, i18n.A("type", "recipe"), i18n.A("file", "recipes.csv"))
		steps(t, body)
		has(t, body, `<p><strong>`+esc(pl.T("admin.import.csv_summary_done", i18n.A("rows", pl.Plural("admin.import.csv_rows", 3)),
			i18n.A("created", "1"), i18n.A("updated", "0"), i18n.A("failed", "2")))+`</strong></p>`)
		errorsCard(t, body)
		atEsc(t, body, `<h2 class="hm-card__title" id="csv-next-title">`, "Next", `</h2>`)
		atEsc(t, body, `<p class="hm-muted">`, "New rows are drafts unless the file gave a status. Check them in the list and publish what is ready.", `</p>`)
		atEsc(t, body, `<span>`, "Import another file", `</span></a>`)
		atEsc(t, body, `<span>`, "Open the list", `</span></a>`)
		if strings.Contains(body, ">Open the list<") || strings.Contains(body, ">Next<") || strings.Contains(body, ">Import another file<") {
			t.Error("English text is left on the report page")
		}
	})

	t.Run("one error, nothing importable and more errors", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		body := r.csvBody(t, r.csvMapped(t, "sku,title,minutes\n1,dup,5\n2,Soup,6\n")+"/dry-run")
		has(t, body, summary("admin.import.csv_summary_dry", 2, 1, 0, 0, pl.Plural("admin.import.csv_have_errors", 1)))

		var sb strings.Builder
		sb.WriteString("sku,title,minutes\n")
		for i := 0; i < entitycsv.MaxListedErrors+5; i++ {
			fmt.Fprintf(&sb, "m%d,dup,5\n", i)
		}
		body = r.csvBody(t, r.csvMapped(t, sb.String())+"/dry-run")
		atEsc(t, body, `<p class="hm-muted">`, "And {n} more.", `</p>`, i18n.A("n", "5"))
		runCard(t, body, pl.Plural("admin.import.csv_import_rows", 0), "No row can be imported. Go back and change the mapping, or fix the file.")
		has(t, body, `<button type="submit" class="hm-btn hm-btn--primary" disabled="disabled">`)
	})

	t.Run("unchanged rows", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		r.a.deps.Content.EntityImport = csvUnchangedImporter{}
		base := r.csvMapped(t, csvFile)
		body := r.csvBody(t, base+"/dry-run")
		has(t, body, summary("admin.import.csv_summary_dry_same", 3, 0, 0, 1, pl.Plural("admin.import.csv_have_errors", 2)))
		if rec := r.post(base+"/run", url.Values{}); rec.Code != http.StatusSeeOther {
			t.Fatalf("run = %d", rec.Code)
		}
		body = r.csvBody(t, base+"/report")
		has(t, body, summary("admin.import.csv_summary_done_same", 3, 0, 0, 1, "2"))
	})
}

// The wizard's error pages, field errors and 422 summary read the pack.
func TestCSVImportRepliesFollowUserLanguage(t *testing.T) {
	t.Parallel()
	P := i18ntest.Pseudo
	esc := template.HTMLEscapeString

	t.Run("unwired", func(t *testing.T) {
		t.Parallel()
		off := newContentRig(t)
		pseudoDefault(t, off.rig)
		rec := off.do("GET", "/admin"+csvBase, "owner-token", nil, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status %d", rec.Code)
		}
		wantErrorPage(t, rec.Body.String(), "Not available", "The CSV import is not available on this server.")
	})

	t.Run("upload not found", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		back := r.a.adminPath + csvBase
		for _, p := range []string{back + "/" + uuid.NewString(), back + "/not-an-id"} {
			rec := r.do("GET", p, "owner-token", nil, nil)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s = %d", p, rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Upload not found", "That upload does not exist or was removed. Uploads are kept for a day.")
			atEsc(t, rec.Body.String(), `<a class="hm-btn hm-btn--primary" href="`+back+`"><span>`, "Back to the CSV import", `</span></a>`)
		}
	})

	t.Run("entity type not found", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		r.csvUploaded(t) // creates the spool directory
		id := uuid.New()
		spool := &entitycsv.Spool{Dir: r.a.deps.Content.CSVSpoolDir}
		if err := spool.SaveState(id, &entitycsv.State{Type: "ghost", FileName: "g.csv", Header: []string{"a"}, Rows: 1}); err != nil {
			t.Fatal(err)
		}
		base := r.a.adminPath + csvBase + "/" + id.String()
		for name, rec := range map[string]*httptest.ResponseRecorder{
			"form":   r.do("GET", base, "owner-token", nil, nil),
			"submit": r.post(base+"/map", csvMapForm(id.String())),
		} {
			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s: status %d", name, rec.Code)
			}
			wantErrorPage(t, rec.Body.String(), "Entity type not found", "That entity type does not exist or was deleted.")
			atEsc(t, rec.Body.String(), `<span>`, "Back to the CSV import", `</span></a>`)
		}
	})

	t.Run("upload field errors", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		pl := pseudoL(t)
		for name, tc := range map[string]struct{ typ, file, label, message string }{
			"no file": {"recipe", "", "CSV file", pl.T("admin.import.csv_choose_file")},
			"no type": {"nope", "a.csv", "Content type", pl.T("admin.import.csv_choose_type")},
			// The engine says why the file is refused; that text is data and stays English.
			"empty file": {"recipe", "e.csv", "CSV file", "The file is empty"},
		} {
			rec := r.upload(t, tc.typ, tc.file, "")
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s: status %d", name, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, esc(P(tc.label))+": "+esc(tc.message)) {
				t.Errorf("%s: no %q label with %q in the summary", name, tc.label, tc.message)
			}
		}
	})

	// The engine's sentence is data and stays English; the heading and the link are the pack's.
	t.Run("run failure", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		base := r.csvMapped(t, csvFile)
		r.a.deps.Content.EntityImport = csvFailingImporter{}
		back := `<a class="hm-btn hm-btn--primary" href="` + base + `"><span>`
		for name, tc := range map[string]struct {
			rec     *httptest.ResponseRecorder
			heading string
		}{
			"dry run": {r.do("GET", base+"/dry-run", "owner-token", nil, nil), "The file could not be checked"},
			"run":     {r.post(base+"/run", url.Values{}), "The import stopped"},
		} {
			if tc.rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("%s: status %d\n%s", name, tc.rec.Code, tc.rec.Body)
			}
			body := tc.rec.Body.String()
			atEsc(t, body, `<h1 class="hm-empty__title">`, tc.heading, `</h1><p class="hm-muted">Store is down.</p>`)
			atEsc(t, body, back, "Back to the mapping", `</span></a>`)
			if strings.Contains(body, ">"+tc.heading+"<") || strings.Contains(body, ">Back to the mapping<") {
				t.Errorf("%s: English text is left on the failure page", name)
			}
		}
	})

	// A chunked body over the limit passes the declared-size check and fails while it is read.
	t.Run("upload too large and unreadable", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		pl := pseudoL(t)
		post := func(body io.Reader, contentType string) string {
			t.Helper()
			req := httptest.NewRequest("POST", "/admin/settings/import/csv", body)
			req.ContentLength = -1
			req.Header.Set("Content-Type", contentType)
			req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
			r.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
			rec := httptest.NewRecorder()
			r.h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status %d\n%s", rec.Code, rec.Body)
			}
			return rec.Body.String()
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("_csrf", csrfValue)
		_ = mw.WriteField("type", "recipe")
		fw, _ := mw.CreateFormFile("file", "big.csv")
		_, _ = fw.Write(bytes.Repeat([]byte("a,b\n"), csvBodyLimit/4+1))
		_ = mw.Close()
		ct := mw.FormDataContentType()
		field := esc(P("CSV file")) + ": "
		if body := post(&buf, ct); !strings.Contains(body, field+esc(pl.T("admin.import.csv_too_large", i18n.A("mb", strconv.Itoa(entitycsv.MaxFileBytes>>20))))) {
			t.Errorf("too large: no pack text in the summary\n%s", body)
		}

		// The closing boundary is missing: the body ends inside the file part.
		trunc := "--b\r\nContent-Disposition: form-data; name=\"_csrf\"\r\n\r\n" + csrfValue + "\r\n" +
			"--b\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.csv\"\r\n\r\nsku,ti"
		if body := post(strings.NewReader(trunc), "multipart/form-data; boundary=b"); !strings.Contains(body, field+esc(pl.T("admin.import.upload_unreadable"))) {
			t.Errorf("unreadable: no pack text in the summary\n%s", body)
		}
	})

	t.Run("mapping refused", func(t *testing.T) {
		t.Parallel()
		r := pseudoCSVRig(t)
		rec := r.upload(t, "recipe", "recipes.csv", csvFile)
		id := csvIDRx.FindStringSubmatch(rec.Header().Get("Location"))[1]
		bad := csvMapForm(id)
		bad.Set("col-0", "ignore")
		rec = r.post(r.a.adminPath+csvBase+"/"+id+"/map", bad)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status %d", rec.Code)
		}
		// The label is the pack's; the engine's sentence after it is data.
		has(t, rec.Body.String(), `<a href="#col-0">`+esc(P("Columns"))+`: Map one column to Key`)
	})
}

// The CSV 413 texts read the site admin language, also before sign-in.
func TestCSVImportBodyLimitFollowsSiteLanguage(t *testing.T) {
	t.Parallel()
	pl := pseudoL(t)
	r := pseudoCSVRig(t)
	refuse := func(path string, size int64, cookie bool) string {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader("x"))
		req.ContentLength = size
		if cookie {
			req.AddCookie(&http.Cookie{Name: "hatamoto_session", Value: "owner-token"})
			r.addFetchMeta(req, "owner-token", map[string]string{"X-CSRF-Token": ""})
		}
		rec := httptest.NewRecorder()
		r.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s: status %d", path, rec.Code)
		}
		return rec.Body.String()
	}
	upload := pl.T("admin.import.csv_too_large", i18n.A("mb", strconv.Itoa(entitycsv.MaxFileBytes>>20)))
	form := pl.T("admin.import.form_too_large_short")
	for _, cookie := range []bool{true, false} {
		if got := refuse(r.a.adminPath+csvBase, csvBodyLimit+1, cookie); !strings.Contains(got, upload) {
			t.Errorf("upload refusal %q, want %q (cookie %v)", got, upload, cookie)
		}
		if got := refuse(r.a.adminPath+csvBase+"/"+uuid.NewString()+"/map", csvFormLimit+1, cookie); !strings.Contains(got, form) {
			t.Errorf("form refusal %q, want %q (cookie %v)", got, form, cookie)
		}
	}
}
