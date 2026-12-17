package app

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"hatamoto.dev/core/internal/database"
	"hatamoto.dev/core/internal/entity"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
	"hatamoto.dev/core/internal/schemaimpact"
)

const maxSchemaFile = 1 << 20

// renameFlag collects repeated --rename old=new values.
type renameFlag map[string]string

func (r renameFlag) String() string { return fmt.Sprint(map[string]string(r)) }

func (r renameFlag) Set(v string) error {
	from, to, ok := strings.Cut(v, "=")
	if !ok || from == "" || to == "" {
		return fmt.Errorf("--rename wants old=new, got %q", v)
	}
	r[from] = to
	return nil
}

// runSchema runs "schema impact": the fingerprint of a content type, what a
// proposed schema would change and which installed plugins and templates use
// the type. It only reads.
func runSchema(ctx context.Context, db *database.DB, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "impact" {
		return errors.New("usage: hatamoto schema impact <slug> [--schema FILE] [--rename old=new]... [--json]")
	}
	var file string
	var asJSON bool
	renames := renameFlag{}
	pos, err := flagSet("schema impact", args[1:], func(fs *flag.FlagSet) {
		fs.StringVar(&file, "schema", "", `proposed schema JSON file ("-" reads stdin)`)
		fs.Var(renames, "rename", "a field renamed in the proposed schema: old=new (repeatable)")
		fs.BoolVar(&asJSON, "json", false, "print the report as JSON")
	})
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hatamoto schema impact <slug> [--schema FILE] [--rename old=new]... [--json]")
	}
	var proposed jsontext.Value
	if file != "" {
		if proposed, err = readSchemaFile(file); err != nil {
			return err
		}
	}
	cur, err := entity.NewPostgresSchemaRepository(db).GetBySlug(ctx, pos[0])
	if err != nil {
		if errors.Is(err, entity.ErrSchemaNotFound) {
			return fmt.Errorf("no content type with slug %q", pos[0])
		}
		return err
	}
	rep, err := schemaimpact.New(schemaimpact.StoreSource(packages.NewStore(db.Pool()))).Impact(ctx, cur, proposed, renames)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(out, rep)
	}
	formatImpact(out, rep)
	return nil
}

func readSchemaFile(path string) (jsontext.Value, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(io.LimitReader(os.Stdin, maxSchemaFile+1))
		if err == nil && len(b) > maxSchemaFile {
			err = fmt.Errorf("the schema on stdin is larger than %d bytes", maxSchemaFile)
		}
	} else {
		b, err = readBounded(path, maxSchemaFile)
	}
	if err != nil {
		return nil, err
	}
	if !jsonx.Valid(b) {
		return nil, fmt.Errorf("%s is not valid JSON", path)
	}
	return jsontext.Value(b), nil
}

// formatImpact prints a report as text: the fingerprint line, then the
// changes, plugins and templates that apply.
func formatImpact(w io.Writer, rep *schemaimpact.Report) {
	switch {
	case rep.Proposed == "":
		fmt.Fprintln(w, rep.Fingerprint)
	case rep.Breaking:
		fmt.Fprintf(w, "%s -> %s (breaking)\n", rep.Fingerprint, rep.Proposed)
	default:
		fmt.Fprintf(w, "%s -> %s\n", rep.Fingerprint, rep.Proposed)
	}
	if len(rep.Changes) > 0 {
		fmt.Fprintln(w, "changes:")
		for _, c := range rep.Changes {
			mark := ""
			if c.Breaking {
				mark = " (breaking)"
			}
			fmt.Fprintf(w, "  %s%s\n", changeText(c), mark)
		}
	}
	if len(rep.Plugins) > 0 {
		fmt.Fprintln(w, "plugins:")
		for _, p := range rep.Plugins {
			switch p.Via {
			case "uses_types":
				state := "current"
				if !p.MatchesCurrent {
					state = "out of date"
				}
				fmt.Fprintf(w, "  %s: built against %s@%s (%s)\n", p.Name, rep.Type, p.Declared, state)
			default:
				fmt.Fprintf(w, "  %s: writes this type%s\n", p.Name, fieldList(p.Fields))
			}
		}
	}
	if len(rep.Unchecked) > 0 {
		fmt.Fprintf(w, "unchecked: %s\n", strings.Join(rep.Unchecked, ", "))
	}
	if len(rep.Templates) > 0 {
		fmt.Fprintln(w, "templates:")
		for _, t := range rep.Templates {
			match := "uses"
			if !t.Certain {
				match = "may use"
			}
			fmt.Fprintf(w, "  %s: %s/%s:%d %s %s\n", t.Package, t.Package, t.File, t.Line, match, t.Field)
		}
	}
}

func fieldList(f []string) string {
	if len(f) == 0 {
		return ""
	}
	return ": " + strings.Join(f, ", ")
}

func changeText(c entity.FieldChange) string {
	switch c.Kind {
	case entity.ChangeRenamed:
		return fmt.Sprintf("%s renamed to %s", c.Field, c.To)
	case entity.ChangeRetyped:
		return fmt.Sprintf("%s retyped %s -> %s", c.Field, c.FromType, c.ToType)
	case entity.ChangeAddedRequired:
		return c.Field + " added as required"
	case entity.ChangeRequired:
		return c.Field + " now required"
	case entity.ChangeOptional:
		return c.Field + " now optional"
	}
	return fmt.Sprintf("%s %s", c.Field, c.Kind)
}
