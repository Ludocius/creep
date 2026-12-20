package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/Ludocius/creep/internal/bench"
)

// sumInjection prints the sum of the injected-text results in files, the
// jobs of one Bench dispatch, as one page. It measures, it does not gate:
// 0 means the page is printed, 2 that a file cannot be read or summed.
func sumInjection(files []string, out io.Writer) int {
	page, err := injectionPage(files)
	if err != nil {
		fmt.Fprintln(out, "benchgate:", err)
		return 2
	}
	fmt.Fprint(out, page)
	return 0
}

func injectionPage(files []string) (string, error) {
	if len(files) == 0 {
		return "", errors.New("-injection needs the results files to sum")
	}
	var parts []bench.Results
	for _, name := range files {
		r, err := readResults(name)
		if err != nil {
			return "", err
		}
		parts = append(parts, r)
	}
	sum, err := bench.MergeInjection(parts)
	if err != nil {
		return "", err
	}
	return sum.Markdown(), nil
}
