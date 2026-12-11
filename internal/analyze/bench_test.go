package analyze

import (
	"runtime"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/bench"
)

const benchN = 500000

func BenchmarkBuild500k(b *testing.B) {
	evs := bench.Generate(benchN)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = Build(evs)
	}
}

func BenchmarkSearchNewest500k(b *testing.B) {
	ix := Build(bench.Generate(benchN))
	queries := []string{"docker", "git commit", "kubectl", "cat"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ix.Search(queries[i%len(queries)], 400)
	}
}

func BenchmarkSearchRanked500k(b *testing.B) {
	ix := Build(bench.Generate(benchN))
	queries := []string{"docker", "git commit", "kubectl", "cat"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ix.SearchRanked(queries[i%len(queries)], 400)
	}
}

func BenchmarkSearchFuzzy500k(b *testing.B) {
	ix := Build(bench.Generate(benchN))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = ix.Search("dokcer", 400)
	}
}

// TestFootprint500k is a report, not an assertion: it prints build time,
// per-query latency and heap use for the full corpus.
func TestFootprint500k(t *testing.T) {
	if testing.Short() {
		t.Skip("footprint test skipped in -short")
	}
	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)

	evs := bench.Generate(benchN)
	start := time.Now()
	ix := Build(evs)
	build := time.Since(start)
	evs = nil
	runtime.GC()
	runtime.ReadMemStats(&m1)

	if len(ix.Events) != benchN {
		t.Fatalf("indexed %d events", len(ix.Events))
	}
	heapMB := float64(m1.HeapAlloc-m0.HeapAlloc) / (1 << 20)
	t.Logf("build: %v for %d events (%.1f µs/event)", build, benchN, float64(build.Microseconds())/benchN)
	t.Logf("heap:  %.0f MB (%.0f B/event), sessions=%d families=%d days=%d",
		heapMB, float64(m1.HeapAlloc-m0.HeapAlloc)/benchN, len(ix.Sessions), len(ix.Clusters), len(ix.Days))

	for _, q := range []string{"docker", "git commit", "kubectl", "cat", "dokcer"} {
		start := time.Now()
		hits := ix.Search(q, 400)
		el := time.Since(start)
		start = time.Now()
		rhits := ix.SearchRanked(q, 400)
		rel := time.Since(start)
		t.Logf("query %-12q newest %-8v (%3d hits)  ranked %-8v (%3d hits)", q, el, len(hits), rel, len(rhits))
	}
}
