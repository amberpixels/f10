// Command greet prints a greeting.
package main

import (
	"flag"
	"fmt"
)

func greeting(name string) string {
	return "Hello, " + name + "!"
}

func main() {
	name := flag.String("name", "world", "who to greet")
	flag.Parse()

	fmt.Println(greeting(*name))
}
