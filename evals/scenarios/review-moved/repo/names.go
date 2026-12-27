package main

import (
	"os"
	"slices"
	"strings"
)

// index is the sorted set of note names in a directory.
type index struct {
	dir    string
	names  []string
	loaded bool
}

func (i *index) all() ([]string, error) {
	if i.loaded {
		return i.names, nil
	}

	entries, err := os.ReadDir(i.dir)
	if err != nil {
		return nil, err
	}

	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".txt"); ok {
			i.names = append(i.names, name)
		}
	}

	slices.Sort(i.names)
	i.loaded = true

	return i.names, nil
}

func (i *index) has(name string) (bool, error) {
	names, err := i.all()

	return slices.Contains(names, name), err
}
