package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/imbecility/httpclient"
)

// main
func main() {
	const targetURL = "https://yandex.ru/pogoda/ru"

	// example of a custom retry config that can be used instead of httpclient.DefaultRetryConfig
	/*
		retryConfig := httpclient.RetryConfig{
			MaxAttempts:   5,
			BaseDelay:     500 * time.Millisecond,
			MaxDelay:      10 * time.Second,
			RetryOnCodes:  []int{429, 500, 502, 503, 504},
			MaxBodyBuffer: 10 * 1024 * 1024, // Buffer up to 10 MB for retries
		}
	*/

	client, err := httpclient.NewHttpClient(httpclient.ClientSettings{
		MaxTimeoutSeconds: 30,
		TargetURL:         targetURL,
		StrictSSL:         true,
		NetMode:           httpclient.NetworkModeIPv4,
		// ProxyURI:          "socks5://127.0.0.1:2080",
		Retry: httpclient.DefaultRetryConfig, // or custom retryConfig
	})
	if err != nil {
		fmt.Printf("client creation error: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		fmt.Printf("request creation error: %v\n", err)
		os.Exit(1)
	}

	// request-specific headers for example, a full set of browser ones - already affixing the transport.
	// req.Header.Set("accept-language", "ru")
	// req.Header.Set("accept-encoding", "gzip, deflate, br, zstd")

	fmt.Println("sending a request...")
	resp, err := client.Do(req)
	if err != nil {
		fmt.Printf("ошибка запроса: %v\n", err)
		os.Exit(1)
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {
			fmt.Printf("[WARN] failed to close the body: %v", err)
		}
	}(resp.Body)

	fmt.Printf("status: %s\n", resp.Status)

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		fmt.Printf("body reading error: %v\n", err)
		os.Exit(1)
	}

	const filename = "yandex_weather.html"
	if err = os.WriteFile(filename, body, 0o644); err != nil {
		fmt.Printf("write error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("stored in %s (%d bytes)\n", filename, len(body))
}
