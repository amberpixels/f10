package main

// catalog answers what notes a directory holds.
type catalog struct {
	idx index
}

func newCatalog(dir string) *catalog {
	return &catalog{idx: index{dir: dir}}
}

func (c *catalog) names() ([]string, error) {
	return c.idx.all()
}

func (c *catalog) exists(name string) (bool, error) {
	return c.idx.has(name)
}
