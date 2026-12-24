// Command evidence verifies a single opt-in evidence manifest and reports
// exact local revision availability without attempting to replay source code.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/everydaydevopsio/bosun/internal/evidence"
)

func main() {
	root := flag.String("dir", "", "approved private manifest store")
	review := flag.String("review-id", "", "stable review identifier")
	attempt := flag.String("attempt-id", "", "attempt identifier")
	repo := flag.String("repo", "", "optional local Git checkout for exact revision verification")
	flag.Parse()
	if *root == "" || *review == "" || *attempt == "" || flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "usage: evidence --dir PRIVATE_DIR --review-id ID --attempt-id ID [--repo CHECKOUT]")
		os.Exit(2)
	}
	_, err := os.Lstat(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "evidence inspection failed:", err)
		os.Exit(1)
	}
	store, err := evidence.OpenStore(*root)
	if err == nil {
		var manifest evidence.Manifest
		manifest, err = store.Read(*review, *attempt)
		if err == nil {
			var result evidence.Assessment
			result, err = evidence.Inspect(manifest, *repo)
			if err == nil {
				err = json.NewEncoder(os.Stdout).Encode(result)
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "evidence inspection failed:", err)
		os.Exit(1)
	}
}
