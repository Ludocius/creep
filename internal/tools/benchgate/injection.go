package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/Ludocius/creep/internal/bench"
)

// sumInjection prints the sum of the injected-text results in files, the
// jobs of one Bench dispatch, as one page, and writes it with its counts
// per twin to jsonOut when that is set. It measures, it does not gate: 0
// means both are written, 2 that a file cannot be read, summed or written.
func sumInjection(files []string, jsonOut string, out io.Writer) int {
	sum, err := injectionSum(files)
	if err == nil && jsonOut != "" {
		err = writeResults(jsonOut, sum)
	}
	if err != nil {
		fmt.Fprintln(out, "benchgate:", err)
		return 2
	}
	fmt.Fprint(out, sum.Markdown())
	return 0
}

func writeResults(name string, r bench.Results) error {
	data, err := r.JSON()
	if err != nil {
		return err
	}
	if err := os.WriteFile(name, data, 0o600); err != nil {
		return fmt.Errorf("write the sum: %w", err)
	}
	return nil
}

func injectionSum(files []string) (bench.Results, error) {
	if len(files) == 0 {
		return bench.Results{}, errors.New("-injection needs the results files to sum")
	}
	var parts []bench.Results
	for _, name := range files {
		r, err := readResults(name)
		if err != nil {
			return bench.Results{}, err
		}
		parts = append(parts, r)
	}
	return bench.MergeInjection(parts)
}
