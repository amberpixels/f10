package records

import "fmt"

// Note is a few words on a record for a list, "" for none. An explain's says
// that the code it names changed since, and nothing where it names none or
// where that is not known. An audit's is how many findings it has, and never
// a number that would leave some out.
func Note(r Record, m Moved) string {
	if r.Kind == Explain {
		if len(r.Paths) > 0 && m.State == Counted && m.Commits > 0 {
			return "Its code changed since"
		}

		return ""
	}

	switch {
	case r.Findings != nil && *r.Findings == 0:
		return "No findings"
	case r.Findings != nil:
		return count(*r.Findings, "finding")
	case r.Bugs != nil:
		return count(*r.Bugs, "bug") + ", the rest not counted"
	}

	return "Findings not counted"
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %ss", n, one)
}
