package orchestratortest

import (
	"net/http"
	"testing"
	"time"
)

// MeasureDowntime waits until a URL answers, then requests it again and again
// until stopMeasure is called. stopMeasure waits until the URL answers once
// more, and returns the longest time without an answer.
func MeasureDowntime(t *testing.T, url string) (stopMeasure func() time.Duration) {
	t.Helper()
	httpClient := http.Client{
		Timeout:   200 * time.Millisecond,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
	waitForAnswer := func() {
		deadline := time.Now().Add(time.Minute)
		for time.Now().Before(deadline) {
			response, err := httpClient.Get(url)
			if err == nil {
				_ = response.Body.Close()
				if response.StatusCode == http.StatusOK {
					return
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Errorf("expected an answer from %s within one minute", url)
	}
	waitForAnswer()

	stopped := make(chan struct{})
	measuredDowntime := make(chan time.Duration)
	go func() {
		longestDowntime := time.Duration(0)
		for {
			lastAnswer := time.Now()
			waitForAnswer()
			longestDowntime = max(longestDowntime, time.Since(lastAnswer))
			select {
			case <-stopped:
				measuredDowntime <- longestDowntime
				return
			default:
			}
		}
	}()
	return func() time.Duration {
		close(stopped)
		return <-measuredDowntime
	}
}
