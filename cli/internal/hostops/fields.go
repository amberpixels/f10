package hostops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/forge"
	"github.com/amberpixels/f10/cli/internal/ui"
)

// FieldWrites is what a write's `--set` pairs come to on a host's issues.
type FieldWrites struct {
	Writes []forge.IssueFieldWrite
	// Keys names the fields Writes sets, for a warning about a failed write
	Keys []string
	// Dropped holds the pairs whose key names no field
	Dropped []string
	// Unclearable holds a create's pairs with an empty value: a new issue
	// has nothing to clear
	Unclearable []string
}

// ResolveFields converts each `--set` pair by its field's type. A key
// matches a field's name ignoring case, and a key given twice keeps its
// last value. A value the field cannot take is refused before any write.
func ResolveFields(pairs []string, fields []forge.IssueField, create bool) (FieldWrites, error) {
	var out FieldWrites

	for i, kv := range pairs {
		key, value, _ := strings.Cut(kv, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)

		if repeated(pairs[i+1:], key) {
			continue
		}

		field, ok := fieldNamed(fields, key)
		if !ok {
			out.Dropped = append(out.Dropped, kv)

			continue
		}

		if value == "" && create {
			out.Unclearable = append(out.Unclearable, kv)

			continue
		}

		w, err := fieldWrite(field, kv, value)
		if err != nil {
			return FieldWrites{}, err
		}

		out.Writes = append(out.Writes, w)
		out.Keys = append(out.Keys, field.Name)
	}

	return out, nil
}

func repeated(later []string, key string) bool {
	for _, kv := range later {
		k, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(strings.TrimSpace(k), key) {
			return true
		}
	}

	return false
}

func fieldNamed(fields []forge.IssueField, key string) (forge.IssueField, bool) {
	for _, f := range fields {
		if strings.EqualFold(f.Name, key) {
			return f, true
		}
	}

	return forge.IssueField{}, false
}

//nolint:lostfield // a select's options are read in optionID
func fieldWrite(f forge.IssueField, kv, value string) (forge.IssueFieldWrite, error) {
	w := forge.IssueFieldWrite{FieldID: f.ID}

	if value == "" {
		w.Delete = true

		return w, nil
	}

	switch f.Type {
	case forge.FieldNumber:
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return w, fmt.Errorf("--set %q: %q takes a number", kv, f.Name)
		}

		w.Number = &n
	case forge.FieldDate:
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return w, fmt.Errorf("--set %q: %q takes a date as YYYY-MM-DD", kv, f.Name)
		}

		w.Date = &value
	case forge.FieldSingleSelect:
		id, err := optionID(f, kv, value)
		if err != nil {
			return w, err
		}

		w.Option = id
	case forge.FieldMultiSelect:
		// an option's own name may hold a comma, so the whole value is tried first
		if id, err := optionID(f, kv, value); err == nil {
			w.Options = []string{id}

			break
		}

		for name := range strings.SplitSeq(value, ",") {
			id, err := optionID(f, kv, strings.TrimSpace(name))
			if err != nil {
				return w, err
			}

			w.Options = append(w.Options, id)
		}
	default:
		w.Text = &value
	}

	return w, nil
}

// optionID refuses a value that is no option in the driver contract's words.
func optionID(f forge.IssueField, kv, name string) (string, error) {
	names := make([]string, 0, len(f.Options))

	for _, o := range f.Options {
		if strings.EqualFold(o.Name, name) {
			return o.ID, nil
		}

		names = append(names, o.Name)
	}

	return "", fmt.Errorf("--set %q is not an option of %q: its options are %s",
		kv, f.Name, strings.Join(names, ", "))
}

// Fields is the repository's issue fields, read fresh on each write: a
// cached list would refuse an option added since. A host without issue
// fields has none, so every pair is dropped there.
func (h Host) Fields(ctx context.Context) ([]forge.IssueField, error) {
	fields, err := h.IssueFields(ctx)
	if errors.Is(err, forge.ErrUnsupported) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("reading the issue fields: %w", err)
	}

	return fields, nil
}

// WarnFieldDrops warns about each pair no write was made for. still says
// what became of the task.
func (h Host) WarnFieldDrops(w io.Writer, f FieldWrites, still string) {
	for _, kv := range f.Dropped {
		WarnDropped(w, h.Tracker(), "--set", kv, still)
	}

	for _, kv := range f.Unclearable {
		ui.Warnf(w, "a new task has no value to clear, so --set %s was dropped; %s", kv, still)
	}
}

// setFields writes the fields last, so a failure says the rest landed.
func (h Host) setFields(ctx context.Context, number string, fields FieldWrites) error {
	if err := h.SetIssueFields(ctx, number, fields.Writes); err != nil {
		return fmt.Errorf("the other properties were written, the fields %s were not: %w",
			strings.Join(fields.Keys, ", "), err)
	}

	return nil
}

// fieldsLine is the issue's fields as one line of a task's doc. It opens
// with a fixed word and holds no line break, so no line starts with a
// field's name: a field named After would read as the task's After: line.
func fieldsLine(values []forge.IssueFieldValue) string {
	if len(values) == 0 {
		return ""
	}

	items := []string{"fields"}
	for _, v := range values {
		items = append(items, oneLine(v.Name)+": "+oneLine(v.Value))
	}

	return strings.Join(items, " · ")
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
