package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/bench"
	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

// runBench measures a synthetic corpus end to end against a temporary database.
// It never touches the real database.
func runBench(args []string) {
	n := 500000
	keep := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--events" || args[i] == "-n":
			if i+1 >= len(args) {
				fatal("--events needs a number")
			}
			var v int
			if _, err := fmt.Sscanf(args[i+1], "%d", &v); err != nil || v < 1000 {
				fatal("--events needs a number >= 1000")
			}
			n = v
			i++
		case args[i] == "--keep":
			keep = true
		default:
			fatal("unknown flag %q", args[i])
		}
	}

	dir, err := os.MkdirTemp("", "histdx-bench-")
	if err != nil {
		fatal("%v", err)
	}
	if !keep {
		defer os.RemoveAll(dir)
	}
	dbPath := filepath.Join(dir, "histdx.db")

	fmt.Printf("histdx bench · %s events\n\n", comma(n))

	runtime.GC()
	var base, after runtime.MemStats
	runtime.ReadMemStats(&base)

	t0 := time.Now()
	evs := bench.Generate(n)
	gen := time.Since(t0)

	db, err := store.Open(dbPath)
	if err != nil {
		fatal("%v", err)
	}
	defer db.Close()

	t0 = time.Now()
	added, err := db.Insert(evs)
	if err != nil {
		fatal("%v", err)
	}
	inserted := time.Since(t0)
	evs = nil
	_ = db.Checkpoint()

	var dbSize int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(dbPath + suffix); err == nil {
			dbSize += fi.Size()
		}
	}

	t0 = time.Now()
	loaded, err := db.Load()
	if err != nil {
		fatal("%v", err)
	}
	load := time.Since(t0)

	t0 = time.Now()
	ix := analyze.Build(loaded)
	build := time.Since(t0)
	loaded = nil

	runtime.GC()
	runtime.ReadMemStats(&after)
	heap := float64(after.HeapAlloc-base.HeapAlloc) / (1 << 20)

	fmt.Printf("  %-22s %v\n", "generate", roundDur(gen))
	fmt.Printf("  %-22s %v  (%s rows)\n", "insert", roundDur(inserted), comma(added))
	if inserted > 0 {
		fmt.Printf("  %-22s %.0f events/s\n", "insert rate", float64(added)/inserted.Seconds())
	}
	fmt.Printf("  %-22s %.0f MB\n", "database", float64(dbSize)/(1<<20))
	fmt.Printf("  %-22s %v\n", "load", roundDur(load))
	fmt.Printf("  %-22s %v  (%.1f µs/event)\n", "build index", roundDur(build), float64(build.Microseconds())/float64(n))
	fmt.Printf("  %-22s %.0f MB  (%.0f B/event)\n", "heap", heap, float64(after.HeapAlloc-base.HeapAlloc)/float64(n))
	fmt.Printf("  %-22s %s sessions · %s families · %s days\n\n",
		"shape", comma(len(ix.Sessions)), comma(len(ix.Clusters)), comma(len(ix.Days)))

	queries := []string{"docker", "git commit", "kubectl", "cat", "dokcer"}
	fmt.Println("  search")
	for _, q := range queries {
		newest := bestOf(5, func() { _ = ix.Search(q, 400) })
		ranked := bestOf(5, func() { _ = ix.SearchRanked(q, 400) })
		fmt.Printf("    %-12q newest %-9v ranked %v\n", q, roundDur(newest), roundDur(ranked))
	}

	fmt.Println("\n  render (120×40)")
	m := tui.New(tui.Options{Index: ix, NoAnim: true, Theme: themeMode, Title: "histdx bench"})
	fmt.Printf("    %-12s %v\n", "timeline", bestOf(3, func() { _ = m.Snapshot(120, 40, "") }))
	m.ShowStream()
	fmt.Printf("    %-12s %v\n", "stream", bestOf(3, func() { _ = m.Snapshot(120, 40, "") }))
	m.ShowCatalog()
	fmt.Printf("    %-12s %v\n", "catalog", bestOf(3, func() { _ = m.Snapshot(120, 40, "") }))
	m.ShowReview(false)
	fmt.Printf("    %-12s %v\n", "review", bestOf(3, func() { _ = m.Snapshot(120, 40, "") }))

	if keep {
		fmt.Printf("\n  kept %s\n", dir)
	}
}

func bestOf(n int, fn func()) time.Duration {
	best := time.Duration(1<<62 - 1)
	for i := 0; i < n; i++ {
		t0 := time.Now()
		fn()
		if d := time.Since(t0); d < best {
			best = d
		}
	}
	return best
}

func roundDur(d time.Duration) time.Duration {
	switch {
	case d < time.Millisecond:
		return d.Round(time.Microsecond)
	case d < time.Second:
		return d.Round(100 * time.Microsecond)
	default:
		return d.Round(10 * time.Millisecond)
	}
}
