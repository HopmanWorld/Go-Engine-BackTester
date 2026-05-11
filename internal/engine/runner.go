package engine

import (
	"runtime"
	"sync"

	"sovereign-engine/internal/data"
	"sovereign-engine/internal/strategy"
)

func Optimize(bars []data.Bar, paramSpace []strategy.Params, workers int) []strategy.Result {
	if workers <= 0 {
		workers = runtime.NumCPU()
	}

	jobs := make(chan strategy.Params, len(paramSpace))
	results := make(chan strategy.Result, len(paramSpace))
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				results <- strategy.RunTest(bars, p)
			}
		}()
	}

	for _, p := range paramSpace {
		jobs <- p
	}
	close(jobs)

	wg.Wait()
	close(results)

	out := make([]strategy.Result, 0, len(paramSpace))
	for result := range results {
		out = append(out, result)
	}
	return out
}
