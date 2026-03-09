package main

import (
	"fmt"
	"os"

	"github.com/acmacalister/portless/internal/cli"
)

func main() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "\033[31mError: %v\033[0m\n", r)
			os.Exit(1)
		}
	}()

	cli.Run()
}
