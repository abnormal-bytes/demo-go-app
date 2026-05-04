package main

import (
	"flag"
	"fmt"
	"github.com/abnormal-bytes/demo-go-app/internal/version"
)

func main() {
	full := flag.Bool("full", false, "Print Full version information")
	flag.Parse()

	if *full {
		fmt.Println(version.FullVersion())
	} else {
		fmt.Println(version.SemVer())
	}
}
