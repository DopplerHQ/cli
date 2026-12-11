/*
Copyright © 2024 Doppler <support@doppler.com>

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
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostRequestPreservesBodyOnRetry(t *testing.T) {
	var attempts atomic.Int32
	expectedPayload := `{"secrets":{"API_KEY":"secret-value"}}`
	var receivedBodies []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		receivedBodies = append(receivedBodies, string(body))

		if attempts.Add(1) == 1 {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("service unavailable"))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer server.Close()

	origAttempts := RequestAttempts
	RequestAttempts = 3
	t.Cleanup(func() { RequestAttempts = origAttempts })

	u, err := url.Parse(server.URL)
	require.NoError(t, err)

	statusCode, _, respBody, err := PostRequest(u, true, nil, []byte(expectedPayload))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, statusCode)
	assert.Equal(t, `{"success":true}`, string(respBody))
	assert.Equal(t, int32(2), attempts.Load())
	assert.Equal(t, []string{expectedPayload, expectedPayload}, receivedBodies)
}

func TestPostRequestExhaustedRetriesReturnsFinalResponse(t *testing.T) {
	var attempts atomic.Int32
	expectedPayload := `{"key":"value"}`

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		assert.Equal(t, expectedPayload, string(body))

		attempts.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("still unavailable"))
	}))
	defer server.Close()

	origAttempts := RequestAttempts
	RequestAttempts = 2
	t.Cleanup(func() { RequestAttempts = origAttempts })

	u, err := url.Parse(server.URL)
	require.NoError(t, err)

	statusCode, _, _, err := PostRequest(u, true, nil, []byte(expectedPayload))
	require.Error(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, statusCode)
	assert.Equal(t, int32(2), attempts.Load())
}
