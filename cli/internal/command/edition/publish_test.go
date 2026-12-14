package edition

import (
	"slices"
	"testing"
)

func TestManifestBuildArgs(t *testing.T) {
	t.Parallel()

	cases := []struct {
		b    manifestBuild
		want []string
	}{
		{manifestBuild{}, []string{"edition", "build", "--manifest", "/m.yaml"}},
		{manifestBuild{source: "/src"}, []string{"edition", "build", "--manifest", "/m.yaml", "--source", "/src"}},
		{manifestBuild{out: "/out"}, []string{"edition", "build", "--manifest", "/m.yaml", "--out", "/out"}},
		{
			manifestBuild{source: "/src", out: "/out"},
			[]string{"edition", "build", "--manifest", "/m.yaml", "--source", "/src", "--out", "/out"},
		},
	}

	for _, c := range cases {
		if got := c.b.args("/m.yaml"); !slices.Equal(got, c.want) {
			t.Errorf("args(%+v) = %v, want %v", c.b, got, c.want)
		}
	}
}

// The line is pasted to the team, so it never carries a remote's credential.
func TestAddTarget(t *testing.T) {
	t.Parallel()

	for remote, want := range map[string]string{
		"git@github.com:acme/acme-edition.git":                "acme/acme-edition",
		"https://github.com/acme/acme-edition":                "acme/acme-edition",
		"https://ci-bot:tok@github.com/acme/acme-edition.git": "acme/acme-edition",
		"https://ci-bot:tok@git.example.com/acme/edition.git": "https://git.example.com/acme/edition.git",
		"https://git.example.com/acme/edition.git":            "https://git.example.com/acme/edition.git",
		"git@git.example.com:acme/edition.git":                "git@git.example.com:acme/edition.git",
		"ssh://git@git.example.com/acme/edition.git":          "ssh://git@git.example.com/acme/edition.git",
	} {
		if got := addTarget(remote); got != want {
			t.Errorf("addTarget(%s) = %s, want %s", remote, got, want)
		}
	}
}
