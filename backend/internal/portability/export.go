package portability

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/media"
)

// ExportOptions control Export.
type ExportOptions struct {
	// MediaDir is the upload directory the media rows' paths are relative to.
	MediaDir string
	// Store, when set, holds the media bytes instead of MediaDir (object
	// storage). It must also implement media.Stater.
	Store media.BlobStore
	// PrivateDir is the local root of private files (rows with private set);
	// PrivateStore, when set, holds them instead (object storage). Both nil
	// means private storage is unavailable and private files count as missing.
	PrivateDir   string
	PrivateStore media.BlobStore
	// SkipMedia leaves the media files (private ones too) out of the archive; the rows still
	// carry their paths. MediaFiles, MediaBytes and MediaMissing stay zero.
	SkipMedia bool
	// NoSubmissions leaves out form submissions (visitor data).
	NoSubmissions bool
	// Secret is the server secret; when set, the header records
	// SecretCheck(Secret) (never the secret). Empty: no check, as before.
	Secret string
	// OnMedia, when set, is called once with the relative path of each media
	// file the rows reference (the stored file and its variants), whether or
	// not the bytes are exported.
	OnMedia func(rel string)
	// OnPrivateMedia is OnMedia for the files of private rows, whose keys are
	// relative to the private store.
	OnPrivateMedia func(rel string)
	// OnMissing, when set, is called with the relative path of each referenced
	// media file that is not on disk.
	OnMissing func(rel string)
	// Now is the archive's timestamp (tests); zero means time.Now.
	Now time.Time
}

// Export streams the site as a tar.gz to w. The database is read in one
// repeatable-read transaction, so the tables agree with each other; each table
// is spooled to a temp file (a tar entry needs its size first), so memory use
// does not grow with the site.
func Export(ctx context.Context, pool *pgxpool.Pool, w io.Writer, opts ExportOptions) (*Manifest, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var picked []table
	for _, t := range tables {
		if t.pii && opts.NoSubmissions {
			continue
		}
		if t.optional {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+t.name).Scan(&exists); err != nil {
				return nil, err
			}
			if !exists {
				continue
			}
		}
		picked = append(picked, t)
	}

	var schemaVersion int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&schemaVersion); err != nil {
		return nil, fmt.Errorf("read schema version (is the database migrated?): %w", err)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	hdr := Header{Format: FormatName, Version: FormatVersion, CreatedAt: now.UTC(), SchemaVersion: schemaVersion, IncludeSubmission: !opts.NoSubmissions, SecretCheck: SecretCheck(opts.Secret)}
	for _, t := range picked {
		hdr.Tables = append(hdr.Tables, t.name)
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	if err := writeJSONEntry(tw, formatEntry, hdr, now); err != nil {
		return nil, err
	}

	man := &Manifest{Rows: map[string]int64{}}
	var mediaPaths, privatePaths []string
	for _, t := range picked {
		n, paths, private, err := exportTable(ctx, tx, tw, t, now)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", t.name, err)
		}
		man.Rows[t.name] = n
		mediaPaths = append(mediaPaths, paths...)
		privatePaths = append(privatePaths, private...)
	}

	for _, st := range []media.BlobStore{opts.Store, opts.PrivateStore} {
		if st != nil {
			if _, ok := st.(media.Stater); !ok && !opts.SkipMedia {
				return nil, errors.New("export: the media store cannot report object sizes")
			}
		}
	}
	lanes := []struct {
		paths  []string
		prefix string
		dir    string
		store  media.BlobStore
		on     func(string)
	}{
		{mediaPaths, mediaPrefix, opts.MediaDir, opts.Store, opts.OnMedia},
		{privatePaths, privateMediaPrefix, opts.PrivateDir, opts.PrivateStore, opts.OnPrivateMedia},
	}
	for _, lane := range lanes {
		seen := map[string]bool{}
		for _, p := range lane.paths {
			if seen[p] {
				continue
			}
			seen[p] = true
			if lane.on != nil {
				lane.on(p)
			}
			if opts.SkipMedia {
				continue
			}
			var size int64
			var err error
			switch {
			case lane.store != nil:
				size, err = addStoreMediaFile(ctx, tw, lane.store, lane.prefix, p, now)
			case lane.dir != "":
				size, err = addMediaFile(tw, lane.dir, lane.prefix, p, now)
			default:
				size = -1 // private storage is unavailable here
			}
			if err != nil {
				return nil, err
			}
			if size >= 0 {
				man.MediaFiles++
				man.MediaBytes += size
			} else {
				man.MediaMissing++
				if opts.OnMissing != nil {
					opts.OnMissing(lane.prefix + p)
				}
			}
		}
	}
	if err := writeJSONEntry(tw, manifestEntry, man, now); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return man, nil
}

func writeJSONEntry(tw *tar.Writer, name string, v any, mod time.Time) error {
	b, err := jsonx.Indent(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), ModTime: mod}); err != nil {
		return err
	}
	_, err = tw.Write(b)
	return err
}

// exportTable writes data/<table>.jsonl (one JSON object per row) and returns
// the row count and, for the media table, the files its rows reference.
func exportTable(ctx context.Context, tx pgx.Tx, tw *tar.Writer, t table, mod time.Time) (int64, []string, []string, error) {
	gen, err := generatedColumns(ctx, tx, t.name)
	if err != nil {
		return 0, nil, nil, err
	}
	expr := "to_jsonb(t)"
	for _, c := range append(append([]string{}, t.drop...), gen...) {
		expr += fmt.Sprintf(" - '%s'", c) // column names come from catalog/our table, never the archive
	}
	// Staged media belongs to an unpublished changeset run: transient state
	// that is neither exported nor restored.
	where := ""
	if t.name == "hatamoto_media" {
		where = " WHERE t.run_id IS NULL"
	}
	rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT %s::text FROM public.%s t%s ORDER BY 1`, expr, t.name, where))
	if err != nil {
		return 0, nil, nil, err
	}
	defer rows.Close()

	spool, err := os.CreateTemp("", "hatamoto-export-*.jsonl")
	if err != nil {
		return 0, nil, nil, err
	}
	defer os.Remove(spool.Name())
	defer spool.Close()
	bw := bufio.NewWriter(spool)

	var (
		n       int64
		paths   []string
		private []string
	)
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return 0, nil, nil, err
		}
		if t.name == "hatamoto_media" {
			ps, isPrivate, err := mediaRefsOf(line)
			if err != nil {
				return 0, nil, nil, err
			}
			if isPrivate {
				private = append(private, ps...)
			} else {
				paths = append(paths, ps...)
			}
		}
		bw.WriteString(line)
		bw.WriteByte('\n')
		n++
	}
	if err := rows.Err(); err != nil {
		return 0, nil, nil, err
	}
	if err := bw.Flush(); err != nil {
		return 0, nil, nil, err
	}
	size, err := spool.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, nil, nil, err
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return 0, nil, nil, err
	}
	if err := tw.WriteHeader(&tar.Header{Name: dataPrefix + t.name + dataSuffix, Mode: 0o644, Size: size, ModTime: mod}); err != nil {
		return 0, nil, nil, err
	}
	_, err = io.Copy(tw, spool)
	return n, paths, private, err
}

// generatedColumns lists the always-generated columns of a table (computed by
// the database, so neither exported nor imported).
func generatedColumns(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, tbl string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_generated = 'ALWAYS'`, tbl)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// mediaPathsOf returns the stored file and the variant files of one media row.
func mediaPathsOf(line string) ([]string, error) {
	paths, _, err := mediaRefsOf(line)
	return paths, err
}

// mediaRefsOf is mediaPathsOf that also says whether the row is private, so
// its files live in the private store.
func mediaRefsOf(line string) ([]string, bool, error) {
	var m struct {
		StoragePath string `json:"storage_path"`
		Private     bool   `json:"private"`
		Variants    []struct {
			Path string `json:"path"`
		} `json:"variants"`
	}
	if err := jsonx.Unmarshal([]byte(line), &m, jsonx.StoredLoose); err != nil {
		return nil, false, err
	}
	out := []string{m.StoragePath}
	for _, v := range m.Variants {
		if v.Path != "" {
			out = append(out, v.Path)
		}
	}
	return out, m.Private, nil
}

// addMediaFile copies one upload into the archive and returns its size, or -1
// when the file is missing on disk (the row is still exported; the import
// reports the gap through the manifest's file count).
func addMediaFile(tw *tar.Writer, dir, prefix, rel string, mod time.Time) (int64, error) {
	clean, err := cleanMediaPath(rel)
	if err != nil {
		return -1, err
	}
	f, err := os.Open(filepath.Join(dir, filepath.FromSlash(clean)))
	if os.IsNotExist(err) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return -1, err
	}
	if !st.Mode().IsRegular() {
		return -1, nil
	}
	if err := tw.WriteHeader(&tar.Header{Name: prefix + clean, Mode: 0o644, Size: st.Size(), ModTime: mod}); err != nil {
		return -1, err
	}
	n, err := io.Copy(tw, io.LimitReader(f, st.Size()))
	if err == nil && n != st.Size() {
		err = fmt.Errorf("%s changed while exporting", clean)
	}
	return st.Size(), err
}

// addStoreMediaFile is addMediaFile over a blob store: it returns the size, or
// -1 when the object is missing.
func addStoreMediaFile(ctx context.Context, tw *tar.Writer, store media.BlobStore, prefix, rel string, mod time.Time) (int64, error) {
	clean, err := cleanMediaPath(rel)
	if err != nil {
		return -1, err
	}
	info, err := store.(media.Stater).Stat(ctx, clean)
	if errors.Is(err, fs.ErrNotExist) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	rc, err := store.Get(ctx, clean)
	if errors.Is(err, fs.ErrNotExist) {
		return -1, nil
	}
	if err != nil {
		return -1, err
	}
	defer rc.Close()
	if err := tw.WriteHeader(&tar.Header{Name: prefix + clean, Mode: 0o644, Size: info.Size, ModTime: mod}); err != nil {
		return -1, err
	}
	n, err := io.Copy(tw, io.LimitReader(rc, info.Size))
	if err == nil && n != info.Size {
		err = fmt.Errorf("%s changed while exporting", clean)
	}
	return info.Size, err
}
