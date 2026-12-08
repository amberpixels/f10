package edition

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParse(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		in, want string
		ok       bool
	}{
		{"", "f10", true},
		{"f10", "f10", true},
		{"acme", "acme", true},
		{" acme-2 ", "acme-2", true},
		{"Acme", "", false},
		{"2acme", "", false},
		{"ac me", "", false},
		{"acme:x", "", false},
		{"a234567890123456789012345678901234", "", false},
	} {
		e, err := Parse(c.in)
		if (err == nil) != c.ok {
			t.Errorf("Parse(%q) err = %v, want ok %v", c.in, err, c.ok)

			continue
		}

		if c.ok && e.Name() != c.want {
			t.Errorf("Parse(%q) = %q, want %q", c.in, e.Name(), c.want)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()

	acme := Of("acme")
	if got := acme.Skill("ship"); got != "/acme:ship" {
		t.Errorf("Skill = %q", got)
	}

	if got := acme.Prefix(); got != "acme:" {
		t.Errorf("Prefix = %q", got)
	}

	if got := acme.Command("resume GH-1"); got != "acme resume GH-1" {
		t.Errorf("Command = %q", got)
	}

	if (Edition{}).Skill("plan") != "/f10:plan" || !(Edition{}).IsDefault() {
		t.Error("the zero edition is not f10")
	}

	if Of("Bad Name") != Default {
		t.Error("an invalid recorded name does not read as f10")
	}
}

func TestFrom(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	if From(ctx) != Process() {
		t.Error("an empty context does not fall back to the process edition")
	}

	if got := From(With(ctx, Of("acme"))); got.Name() != "acme" {
		t.Errorf("From = %q", got.Name())
	}
}

// The client's edition reaches the handler through the header; a request
// with none, or a bad one, keeps the server's.
func TestHeaderRoundTrip(t *testing.T) {
	t.Parallel()

	var seen string

	h := Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = From(r.Context()).Name()
	}))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	for _, c := range []struct {
		client Doer
		header string
		want   string
	}{
		{Client(srv.Client(), Of("acme")), "", "acme"},
		{srv.Client(), "", Process().Name()},
		{srv.Client(), "Not Valid", Process().Name()},
	} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
		if c.header != "" {
			req.Header.Set(Header, c.header)
		}

		res, err := c.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}

		_ = res.Body.Close()

		if seen != c.want {
			t.Errorf("handler saw %q, want %q", seen, c.want)
		}
	}
}
