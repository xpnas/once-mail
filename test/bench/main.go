package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: bench <http|ws|smtp|all>")
		os.Exit(1)
	}

	switch os.Args[1] {
	case "http":
		benchHTTP()
	case "ws":
		benchWebSocket()
	case "smtp":
		benchSMTP()
	case "all":
		benchHTTP()
		fmt.Println()
		benchWebSocket()
		fmt.Println()
		benchSMTP()
	default:
		fmt.Println("Unknown command:", os.Args[1])
	}
}

// ========== HTTP Benchmark ==========

func benchHTTP() {
	fmt.Println("=== HTTP Static File Benchmark ===")
	url := "http://127.0.0.1:3000/"
	concurrency := 100
	totalRequests := 10000
	duration := benchHTTPRun(url, concurrency, totalRequests)
	fmt.Printf("Concurrency: %d | Total: %d\n", concurrency, totalRequests)
	fmt.Printf("Duration: %v\n", duration)
	fmt.Printf("RPS: %.0f\n", float64(totalRequests)/duration.Seconds())
}

func benchHTTPRun(url string, concurrency, total int) time.Duration {
	var wg sync.WaitGroup
	ch := make(chan struct{}, total)
	for i := 0; i < total; i++ {
		ch <- struct{}{}
	}
	close(ch)

	var successCount, errorCount atomic.Int64
	latencies := make([]time.Duration, total)
	var latIdx atomic.Int64

	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        concurrency,
			MaxIdleConnsPerHost: concurrency,
			IdleConnTimeout:     30 * time.Second,
		},
	}

	start := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range ch {
				t := time.Now()
				resp, err := client.Get(url)
				elapsed := time.Since(t)
				idx := latIdx.Add(1) - 1
				if idx < int64(total) {
					latencies[idx] = elapsed
				}
				if err != nil {
					errorCount.Add(1)
					continue
				}
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				successCount.Add(1)
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	n := int(latIdx.Load())
	if n > total {
		n = total
	}
	sort.Slice(latencies[:n], func(i, j int) bool { return latencies[i] < latencies[j] })

	fmt.Printf("Success: %d | Errors: %d\n", successCount.Load(), errorCount.Load())
	if n > 0 {
		fmt.Printf("Latency  p50: %v\n", latencies[n*50/100])
		fmt.Printf("Latency  p95: %v\n", latencies[n*95/100])
		fmt.Printf("Latency  p99: %v\n", latencies[n*99/100])
		fmt.Printf("Latency  max: %v\n", latencies[n-1])
	}
	return elapsed
}

// ========== WebSocket Benchmark ==========

func benchWebSocket() {
	fmt.Println("=== WebSocket Benchmark ===")
	concurrency := 500
	duration := 10 * time.Second

	var connectedCount, msgCount, errorCount atomic.Int64
	var wg sync.WaitGroup

	start := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			conn, _, err := websocket.DefaultDialer.Dial("ws://127.0.0.1:3000/ws", nil)
			if err != nil {
				errorCount.Add(1)
				return
			}
			connectedCount.Add(1)
			defer conn.Close()

			conn.WriteJSON(map[string]string{"type": "request_shortid"})

			conn.SetReadDeadline(time.Now().Add(duration))
			for {
				_, _, err := conn.ReadMessage()
				if err != nil {
					break
				}
				msgCount.Add(1)
			}
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)

	fmt.Printf("Connections attempted: %d\n", concurrency)
	fmt.Printf("Connected: %d | Errors: %d\n", connectedCount.Load(), errorCount.Load())
	fmt.Printf("Messages received: %d\n", msgCount.Load())
	fmt.Printf("Duration: %v\n", elapsed)
	fmt.Printf("Conn/s: %.0f\n", float64(connectedCount.Load())/elapsed.Seconds())
}

// ========== SMTP Benchmark ==========

func benchSMTP() {
	fmt.Println("=== SMTP Benchmark ===")
	concurrency := 50
	totalMails := 5000

	var wg sync.WaitGroup
	ch := make(chan int, totalMails)
	for i := 0; i < totalMails; i++ {
		ch <- i
	}
	close(ch)

	var successCount, errorCount atomic.Int64
	latencies := make([]time.Duration, totalMails)
	var latIdx atomic.Int64

	start := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range ch {
				t := time.Now()
				err := sendTestMail(idx)
				elapsed := time.Since(t)
				li := latIdx.Add(1) - 1
				if li < int64(totalMails) {
					latencies[li] = elapsed
				}
				if err != nil {
					errorCount.Add(1)
				} else {
					successCount.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	n := int(latIdx.Load())
	if n > totalMails {
		n = totalMails
	}
	sort.Slice(latencies[:n], func(i, j int) bool { return latencies[i] < latencies[j] })

	fmt.Printf("Concurrency: %d | Total: %d\n", concurrency, totalMails)
	fmt.Printf("Success: %d | Errors: %d\n", successCount.Load(), errorCount.Load())
	fmt.Printf("Duration: %v\n", elapsed)
	fmt.Printf("Mails/s: %.0f\n", float64(successCount.Load())/elapsed.Seconds())
	if n > 0 {
		fmt.Printf("Latency  p50: %v\n", latencies[n*50/100])
		fmt.Printf("Latency  p95: %v\n", latencies[n*95/100])
		fmt.Printf("Latency  p99: %v\n", latencies[n*99/100])
		fmt.Printf("Latency  max: %v\n", latencies[n-1])
	}
}

func sendTestMail(idx int) error {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:25", 5*time.Second)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer conn.Close()

	conn.SetDeadline(time.Now().Add(10 * time.Second))

	reader := make([]byte, 1024)

	if _, err := conn.Read(reader); err != nil {
		return fmt.Errorf("greeting: %w", err)
	}

	commands := []string{
		"EHLO bench\r\n",
		fmt.Sprintf("MAIL FROM:<bench%d@test.com>\r\n", idx),
		fmt.Sprintf("RCPT TO:<testuser%d@localhost>\r\n", idx%100),
		"DATA\r\n",
	}

	for _, cmd := range commands {
		if _, err := conn.Write([]byte(cmd)); err != nil {
			return fmt.Errorf("write: %w", err)
		}
		if _, err := conn.Read(reader); err != nil {
			return fmt.Errorf("read: %w", err)
		}
	}

	body := fmt.Sprintf(strings.Join([]string{
		"From: bench%d@test.com",
		"To: testuser%d@localhost",
		"Subject: Bench Test #%d",
		"Date: Mon, 31 Mar 2026 12:00:00 +0000",
		"Content-Type: text/plain; charset=utf-8",
		"",
		"This is benchmark email number %d.",
		"\r\n.\r\n",
	}, "\r\n"), idx, idx%100, idx, idx)

	if _, err := conn.Write([]byte(body)); err != nil {
		return fmt.Errorf("body write: %w", err)
	}
	if _, err := conn.Read(reader); err != nil {
		return fmt.Errorf("body response: %w", err)
	}

	conn.Write([]byte("QUIT\r\n"))
	return nil
}
