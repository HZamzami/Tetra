// Command places converts Maximo "List of Locations" exports (one HTML .xls
// per مشعر) into internal/db/seed/places.tsv, which Tetra loads on boot.
//
//	go run ./cmd/places -o internal/db/seed/places.tsv [-tickets "2nd anal .xlsx"] mina.xls arafat.xls muzdalifa.xls external.xls
//
// -tickets takes a season "List of Service Requests" workbook: reporters'
// coordinates confirm, correct or fill Maximo's, and the مربع / منطقة they
// named fill signs whose Maximo description is generic.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/HZamzami/tetra/internal/places"
)

func main() {
	out := flag.String("o", "internal/db/seed/places.tsv", "output TSV")
	tickets := flag.String("tickets", "", "service-request workbook (.xlsx) used to check coordinates")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: places [-o out.tsv] export.xls…")
		os.Exit(2)
	}
	var all []places.Place
	for _, path := range flag.Args() {
		f, err := os.Open(path) //nolint:gosec // paths are the operator's own command-line arguments
		if err != nil {
			fail(err)
		}
		rows, err := places.ReadExport(f)
		_ = f.Close()
		if err != nil {
			fail(fmt.Errorf("%s: %w", path, err))
		}
		ps := places.Build(rows)
		fmt.Fprintf(os.Stderr, "%s: %d rows → %d places\n", path, len(rows), len(ps))
		all = append(all, ps...)
	}
	if *tickets != "" {
		f, err := os.Open(*tickets)
		if err != nil {
			fail(err)
		}
		t, n, err := places.ReadTickets(f)
		_ = f.Close()
		if err != nil {
			fail(fmt.Errorf("%s: %w", *tickets, err))
		}
		fmt.Fprintf(os.Stderr, "%s: %d service requests on %d location codes\n", *tickets, n, len(t))
		for k, v := range places.Enrich(all, t) {
			fmt.Fprintf(os.Stderr, "  %-32s %d\n", k, v)
		}
	}
	// Stable order keeps diffs reviewable; first occurrence wins on a repeated (مشعر, code).
	seen := map[string]bool{}
	uniq := all[:0]
	for _, p := range all {
		k := p.Location + "|" + p.Code
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, p)
		}
	}
	all = uniq
	places.UniqueLabels(all)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Location != all[j].Location {
			return all[i].Location < all[j].Location
		}
		return all[i].Code < all[j].Code
	})

	f, err := os.Create(*out)
	if err != nil {
		fail(err)
	}
	w := csv.NewWriter(f)
	w.Comma = '\t'
	_ = w.Write(places.Header)
	stats := map[string]int{}
	for _, p := range all {
		_ = w.Write(p.Fields())
		stats[p.Location+" "+p.Kind]++
		stats["coords "+p.Quality]++
	}
	w.Flush()
	if err := w.Error(); err != nil {
		fail(err)
	}
	if err := f.Close(); err != nil {
		fail(err)
	}
	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, "  %-22s %d\n", k, stats[k])
	}
	fmt.Fprintf(os.Stderr, "wrote %d places to %s\n", len(all), *out)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "places:", err)
	os.Exit(1)
}
