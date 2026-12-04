// Command loadtest sends chat requests to the gateway from many concurrent
// workers and reports throughput, status codes and latency percentiles.
//
//	go run ./cmd/loadtest -url http://localhost:8090 -c 200 -d 15s
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"sync"
	"time"
)

func main() {
	url := flag.String("url", "http://localhost:8090", "gateway base URL")
	concurrency := flag.Int("c", 100, "concurrent workers")
	duration := flag.Duration("d", 10*time.Second, "test duration")
	model := flag.String("model", "mock-1", "model to request")
	keys := flag.Int("keys", 1000, "distinct API keys to spread requests over (each has its own rate limit)")
	noCache := flag.Bool("no-cache", true, "send Cache-Control: no-cache so every request reaches the provider")
	flag.Parse()

	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        *concurrency * 2,
			MaxIdleConnsPerHost: *concurrency * 2,
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), *duration)
	defer cancel()

	type result struct {
		status  int
		latency time.Duration
	}
	results := make([][]result, *concurrency)

	var wg sync.WaitGroup
	start := time.Now()
	for w := range *concurrency {
		wg.Go(func() {
			for i := 0; ctx.Err() == nil; i++ {
				body, _ := json.Marshal(map[string]any{
					"model":    *model,
					"messages": []map[string]string{{"role": "user", "content": fmt.Sprintf("load test request %d from worker %d", i, w)}},
				})
				req, _ := http.NewRequestWithContext(ctx, http.MethodPost, *url+"/v1/chat/completions", bytes.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", fmt.Sprintf("Bearer load-%d", (w*7919+i)%*keys))
				if *noCache {
					req.Header.Set("Cache-Control", "no-cache")
				}

				t := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					results[w] = append(results[w], result{status: 0, latency: time.Since(t)})
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				results[w] = append(results[w], result{status: resp.StatusCode, latency: time.Since(t)})
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(start)

	statuses := map[int]int{}
	var latencies []time.Duration
	for _, rs := range results {
		for _, r := range rs {
			statuses[r.status]++
			if r.status == http.StatusOK {
				latencies = append(latencies, r.latency)
			}
		}
	}
	total := 0
	for _, n := range statuses {
		total += n
	}
	if total == 0 {
		fmt.Fprintln(os.Stderr, "no requests completed")
		os.Exit(1)
	}
	slices.Sort(latencies)

	fmt.Printf("duration      %s\n", elapsed.Round(time.Millisecond))
	fmt.Printf("concurrency   %d\n", *concurrency)
	fmt.Printf("requests      %d\n", total)
	fmt.Printf("throughput    %.0f req/s (%.0f successful req/s)\n",
		float64(total)/elapsed.Seconds(), float64(statuses[http.StatusOK])/elapsed.Seconds())

	codes := make([]int, 0, len(statuses))
	for c := range statuses {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	fmt.Print("status codes ")
	for _, c := range codes {
		label := fmt.Sprint(c)
		if c == 0 {
			label = "error"
		}
		fmt.Printf(" %s=%d", label, statuses[c])
	}
	fmt.Println()

	if len(latencies) > 0 {
		pct := func(p float64) time.Duration { return latencies[int(p*float64(len(latencies)-1))] }
		fmt.Printf("latency (200) p50=%s p95=%s p99=%s max=%s\n",
			pct(0.50).Round(time.Microsecond*100), pct(0.95).Round(time.Microsecond*100),
			pct(0.99).Round(time.Microsecond*100), latencies[len(latencies)-1].Round(time.Microsecond*100))
	}
}
