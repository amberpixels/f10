// Command greet prints a greeting.
package main

import (
	"flag"
	"fmt"
	"strings"
)

func greeting(name string, shout bool) string {
	// a form left empty sends a blank name, which would greet nobody
	if strings.TrimSpace(name) == "" {
		name = "world"
	}

	text := "Hello, " + name + "!"
	if shout {
		text = strings.ToUpper(text)
	}

	return text
}

func main() {
	name := flag.String("name", "world", "who to greet")
	shout := flag.Bool("shout", false, "greet in capitals")
	flag.Parse()

	fmt.Println(greeting(*name, *shout))
}
