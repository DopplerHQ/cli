/*
Copyright © 2026 Doppler <support@doppler.com>

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/
package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestPollSecretsChangeTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// answer that the secrets are current, long after the poll should have given up
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	defer server.Close()

	defer func(poll time.Duration, request time.Duration) { pollTimeout, TimeoutDuration = poll, request }(pollTimeout, TimeoutDuration)

	testCases := map[string]struct {
		pollTimeout     time.Duration
		timeoutDuration time.Duration
	}{
		"poll timeout":            {pollTimeout: 50 * time.Millisecond, timeoutDuration: time.Minute},
		"shorter request timeout": {pollTimeout: time.Minute, timeoutDuration: 50 * time.Millisecond},
		// a zero or negative client timeout means no timeout at all
		"zero request timeout":     {pollTimeout: 50 * time.Millisecond, timeoutDuration: 0},
		"negative request timeout": {pollTimeout: 50 * time.Millisecond, timeoutDuration: -time.Second},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			pollTimeout, TimeoutDuration = testCase.pollTimeout, testCase.timeoutDuration

			result, _, err := PollSecretsChange(server.URL, true, "0123456789abcdef0123456789abcdef")
			assert.Equal(t, PollUnavailable, result)
			assert.False(t, err.IsNil())
		})
	}
}

func TestPollSecretsChangeHold(t *testing.T) {
	testCases := map[string]struct {
		statusCode int
		retryAfter string
		result     PollResult
		delay      time.Duration
	}{
		"service unavailable":          {statusCode: http.StatusServiceUnavailable, retryAfter: "30", result: PollHold, delay: 30 * time.Second},
		"too many requests":            {statusCode: http.StatusTooManyRequests, retryAfter: "30", result: PollHold, delay: 30 * time.Second},
		"no retry after":               {statusCode: http.StatusServiceUnavailable, result: PollUnavailable},
		"http date":                    {statusCode: http.StatusServiceUnavailable, retryAfter: "Wed, 21 Oct 2026 07:28:00 GMT", result: PollUnavailable},
		"negative":                     {statusCode: http.StatusServiceUnavailable, retryAfter: "-30", result: PollUnavailable},
		"fraction":                     {statusCode: http.StatusServiceUnavailable, retryAfter: "1.5", result: PollUnavailable},
		"other status":                 {statusCode: http.StatusInternalServerError, retryAfter: "30", result: PollUnavailable},
		"zero is clamped":              {statusCode: http.StatusServiceUnavailable, retryAfter: "0", result: PollHold, delay: time.Second},
		"an hour is clamped":           {statusCode: http.StatusServiceUnavailable, retryAfter: "3600", result: PollHold, delay: 15 * time.Minute},
		"too large to parse is capped": {statusCode: http.StatusTooManyRequests, retryAfter: "99999999999999999999999", result: PollHold, delay: 15 * time.Minute},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if testCase.retryAfter != "" {
					w.Header().Set("Retry-After", testCase.retryAfter)
				}
				w.WriteHeader(testCase.statusCode)
			}))
			defer server.Close()

			result, delay, err := PollSecretsChange(server.URL, true, "0123456789abcdef0123456789abcdef")
			assert.Equal(t, testCase.result, result)
			assert.Equal(t, testCase.delay, delay)
			assert.Equal(t, testCase.result == PollUnavailable, !err.IsNil())
		})
	}
}
