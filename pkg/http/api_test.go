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

			result, err := PollSecretsChange(server.URL, true, "0123456789abcdef0123456789abcdef")
			assert.Equal(t, PollUnavailable, result)
			assert.False(t, err.IsNil())
		})
	}
}
