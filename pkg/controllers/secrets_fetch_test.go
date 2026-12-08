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
package controllers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DopplerHQ/cli/pkg/crypto"
	clihttp "github.com/DopplerHQ/cli/pkg/http"
	"github.com/DopplerHQ/cli/pkg/models"
	"github.com/DopplerHQ/cli/pkg/utils"
	"github.com/stretchr/testify/assert"
)

const (
	pollPath       = "/v4/secrets/poll"
	v4DownloadPath = "/v4/configs/config/secrets/download"
	v3DownloadPath = "/v3/configs/config/secrets/download"
	redirectedPath = "/redirected"

	pollETagA = "0123456789abcdef0123456789abcdef"
	pollETagB = "fedcba9876543210fedcba9876543210"
)

// stubAPI records the requests it receives. A path without a handler answers 404, as it does on a server without v4.
type stubAPI struct {
	*httptest.Server
	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []*http.Request
}

func newStubAPI(t *testing.T) *stubAPI {
	stub := &stubAPI{handlers: map[string]http.HandlerFunc{}}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.mu.Lock()
		stub.requests = append(stub.requests, r)
		handler := stub.handlers[r.URL.Path]
		stub.mu.Unlock()

		if handler == nil {
			http.NotFound(w, r)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(stub.Close)
	return stub
}

func (stub *stubAPI) handle(path string, handler http.HandlerFunc) {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	stub.handlers[path] = handler
}

func (stub *stubAPI) requestsTo(path string) []*http.Request {
	stub.mu.Lock()
	defer stub.mu.Unlock()
	var requests []*http.Request
	for _, r := range stub.requests {
		if r.URL.Path == path {
			requests = append(requests, r)
		}
	}
	return requests
}

func (stub *stubAPI) count(path string) int {
	return len(stub.requestsTo(path))
}

// ifNoneMatch returns the etag sent with each request to the path
func (stub *stubAPI) ifNoneMatch(path string) []string {
	var etags []string
	for _, r := range stub.requestsTo(path) {
		etags = append(etags, r.Header.Get("If-None-Match"))
	}
	return etags
}

func respond(statusCode int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(body))
	}
}

func respondAs(contentType string, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write([]byte(body))
	}
}

func v4Download(pollETag string, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if pollETag != "" {
			w.Header().Set("X-Poll-ETag", pollETag)
		}
		respondAs("application/json; charset=utf-8", body)(w, r)
	}
}

func v3Download(etag string, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		_, _ = w.Write([]byte(body))
	}
}

// secretsFetch holds the arguments of a FetchSecrets call
type secretsFetch struct {
	localConfig       models.ScopedOptions
	enableCache       bool
	fallbackOpts      FallbackOptions
	metadataPath      string
	nameTransformer   *models.SecretsNameTransformer
	dynamicSecretsTTL time.Duration
	format            models.SecretsFormat
	secretNames       []string
	allowPollHold     bool
}

func newSecretsFetch(t *testing.T, host string) secretsFetch {
	dir := t.TempDir()
	return secretsFetch{
		localConfig: models.ScopedOptions{
			Token:          models.ScopedOption{Value: "token"},
			APIHost:        models.ScopedOption{Value: host},
			VerifyTLS:      models.ScopedOption{Value: "true"},
			EnclaveProject: models.ScopedOption{Value: "project"},
			EnclaveConfig:  models.ScopedOption{Value: "config"},
		},
		enableCache:   true,
		fallbackOpts:  FallbackOptions{Enable: true, Path: filepath.Join(dir, "fallback"), Passphrase: "passphrase"},
		metadataPath:  filepath.Join(dir, "metadata"),
		format:        models.JSON,
		allowPollHold: true,
	}
}

func (fetch secretsFetch) run() (string, bool) {
	secrets, fromCache := FetchSecrets(fetch.localConfig, fetch.enableCache, fetch.fallbackOpts, fetch.metadataPath, fetch.nameTransformer, fetch.dynamicSecretsTTL, fetch.format, fetch.secretNames, fetch.allowPollHold)
	return string(secrets), fromCache
}

func readFile(t *testing.T, path string) string {
	contents, err := os.ReadFile(path)
	assert.NoError(t, err)
	return string(contents)
}

func TestFetchSecretsPollsOnceDownloaded(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	fetch := newSecretsFetch(t, stub.URL)

	// nothing is cached yet, so there's nothing a poll could stand in for
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 0, stub.count(pollPath))
	assert.Equal(t, "Bearer token", stub.requestsTo(v4DownloadPath)[0].Header.Get("Authorization"))
	assert.Equal(t, "config=config&format=json&include_dynamic_secrets=true&project=project", stub.requestsTo(v4DownloadPath)[0].URL.RawQuery)

	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.True(t, fromCache)
	assert.Equal(t, 1, stub.count(v4DownloadPath))
	poll := stub.requestsTo(pollPath)[0]
	assert.Equal(t, "GET", poll.Method)
	assert.Equal(t, `"`+pollETagA+`"`, poll.Header.Get("If-None-Match"))
	assert.Empty(t, poll.Header.Get("Authorization"))
	assert.Empty(t, poll.URL.RawQuery)

	stub.handle(pollPath, respond(http.StatusOK, ""))
	stub.handle(v4DownloadPath, v4Download(pollETagB, `{"SECRET":"2"}`))
	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 2, stub.count(v4DownloadPath))

	// the new secrets are cached with the poll etag they were downloaded with
	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.True(t, fromCache)
	assert.Equal(t, []string{`"` + pollETagA + `"`, `"` + pollETagA + `"`, `"` + pollETagB + `"`}, stub.ifNoneMatch(pollPath))
	assert.Equal(t, 2, stub.count(v4DownloadPath))
	assert.Equal(t, 0, stub.count(v3DownloadPath))
}

func TestFetchSecretsTrailingSlashOnHost(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	fetch := newSecretsFetch(t, stub.URL+"/")

	fetch.run()
	_, fromCache := fetch.run()
	assert.True(t, fromCache)
	assert.Equal(t, 1, stub.count(v4DownloadPath))
	assert.Equal(t, 1, stub.count(pollPath))
}

func TestFetchSecretsPollUnavailable(t *testing.T) {
	// a poll that followed a redirect would send the poll etag here and trust the answer
	elsewhere := newStubAPI(t)
	elsewhere.handle(pollPath, respond(http.StatusNotModified, ""))

	testCases := map[string]http.HandlerFunc{
		"redis is down":      respond(http.StatusServiceUnavailable, ""),
		"no poll service":    http.NotFound,
		"redirect elsewhere": http.RedirectHandler(elsewhere.URL+pollPath, http.StatusFound).ServeHTTP,
	}

	for name, poll := range testCases {
		t.Run(name, func(t *testing.T) {
			stub := newStubAPI(t)
			stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
			fetch := newSecretsFetch(t, stub.URL)
			fetch.run()

			stub.handle(pollPath, poll)
			stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
			secrets, fromCache := fetch.run()
			assert.Equal(t, `{"SECRET":"2"}`, secrets)
			assert.False(t, fromCache)
			assert.Equal(t, 1, stub.count(pollPath))
			assert.Equal(t, 1, stub.count(v4DownloadPath))
			assert.Equal(t, 0, elsewhere.count(pollPath))

			// the poll etag isn't for the secrets v3 returned and the failure isn't remembered, so the next fetch downloads using v4
			stub.handle(pollPath, respond(http.StatusNotModified, ""))
			stub.handle(v4DownloadPath, v4Download(pollETagB, `{"SECRET":"3"}`))
			secrets, fromCache = fetch.run()
			assert.Equal(t, `{"SECRET":"3"}`, secrets)
			assert.False(t, fromCache)
			assert.Equal(t, 1, stub.count(pollPath))
		})
	}
}

func TestFetchSecretsPollOutage(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()

	// v3 returns the secrets that are cached, which the poll etag is still for
	stub.handle(pollPath, respond(http.StatusServiceUnavailable, ""))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	for i := 0; i < 3; i++ {
		secrets, _ := fetch.run()
		assert.Equal(t, `{"SECRET":"1"}`, secrets)
	}
	// one download, after which v3 is asked whether the secrets have changed
	assert.Equal(t, []string{"", "v3-etag", "v3-etag"}, stub.ifNoneMatch(v3DownloadPath))
	assert.Equal(t, 3, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v4DownloadPath))

	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.True(t, fromCache)
	assert.Equal(t, 4, stub.count(pollPath))
	assert.Equal(t, 3, stub.count(v3DownloadPath))
	assert.Equal(t, 1, stub.count(v4DownloadPath))
}

func respondHold(statusCode int, retryAfter string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", retryAfter)
		w.WriteHeader(statusCode)
	}
}

func readMetadata(t *testing.T, path string) models.SecretsFileMetadata {
	metadata, err := MetadataFile(path)
	assert.True(t, err.IsNil())
	return metadata
}

func setPollHold(t *testing.T, path string, holdLimit time.Time, holdUntil time.Time) {
	metadata := readMetadata(t, path)
	metadata.PollHoldLimit, metadata.PollHoldUntil = holdLimit.Unix(), holdUntil.Unix()
	err := WriteMetadataFile(path, metadata)
	assert.True(t, err.IsNil())
}

// assertNewPollHoldStreak checks that a streak of holds began between the times, with a limit of MaxPollHold give or take the jitter
func assertNewPollHoldStreak(t *testing.T, metadata models.SecretsFileMetadata, before time.Time, after time.Time) {
	assert.GreaterOrEqual(t, metadata.PollHoldLimit, before.Add(clihttp.MaxPollHold-pollHoldJitter).Unix())
	assert.LessOrEqual(t, metadata.PollHoldLimit, after.Add(clihttp.MaxPollHold+pollHoldJitter).Unix())
}

func TestFetchSecretsPollHold(t *testing.T) {
	for _, statusCode := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		t.Run(http.StatusText(statusCode), func(t *testing.T) {
			stub := newStubAPI(t)
			stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
			fetch := newSecretsFetch(t, stub.URL)
			fetch.run()

			stub.handle(pollPath, respondHold(statusCode, "60"))
			stub.handle(v4DownloadPath, v4Download(pollETagB, `{"SECRET":"2"}`))
			stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
			before := time.Now()
			secrets, fromCache := fetch.run()
			after := time.Now()
			assert.Equal(t, `{"SECRET":"1"}`, secrets)
			assert.True(t, fromCache)
			assert.Equal(t, 1, stub.count(pollPath))
			assert.Equal(t, 1, stub.count(v4DownloadPath))
			assert.Equal(t, 0, stub.count(v3DownloadPath))

			metadata := readMetadata(t, fetch.metadataPath)
			assert.Equal(t, pollETagA, metadata.PollETag)
			assertNewPollHoldStreak(t, metadata, before, after)
			assert.GreaterOrEqual(t, metadata.PollHoldUntil, before.Add(time.Minute).Unix())
			assert.LessOrEqual(t, metadata.PollHoldUntil, after.Add(time.Minute+time.Second).Unix())

			// until the hold is over, the poll service isn't asked again
			stub.handle(pollPath, respond(http.StatusOK, ""))
			secrets, fromCache = fetch.run()
			assert.Equal(t, `{"SECRET":"1"}`, secrets)
			assert.True(t, fromCache)
			assert.Equal(t, 1, stub.count(pollPath))
			assert.Equal(t, 1, stub.count(v4DownloadPath))
			assert.Equal(t, 0, stub.count(v3DownloadPath))
		})
	}
}

func TestFetchSecretsPollHoldTimedFromAnswer(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Unix(2000000000, int64(400*time.Millisecond)).UnixNano())
	defer func(now func() time.Time) { timeNow = now }(timeNow)
	timeNow = func() time.Time { return time.Unix(0, clock.Load()) }

	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()

	// the poll takes 3 seconds to answer
	stub.handle(pollPath, func(w http.ResponseWriter, r *http.Request) {
		clock.Add(int64(3 * time.Second))
		respondHold(http.StatusServiceUnavailable, "1")(w, r)
	})
	_, fromCache := fetch.run()
	assert.True(t, fromCache)
	// a second from 2000000003.4, rounded up
	assert.Equal(t, int64(2000000005), readMetadata(t, fetch.metadataPath).PollHoldUntil)
}

func TestFetchSecretsPollHoldStreak(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()

	// a hold can't run past the limit of the streak it continues
	stub.handle(pollPath, respondHold(http.StatusServiceUnavailable, "300"))
	holdLimit := time.Now().Add(2 * time.Minute)
	setPollHold(t, fetch.metadataPath, holdLimit, time.Now().Add(-time.Second))
	_, fromCache := fetch.run()
	assert.True(t, fromCache)
	metadata := readMetadata(t, fetch.metadataPath)
	assert.Equal(t, holdLimit.Unix(), metadata.PollHoldLimit)
	assert.Equal(t, holdLimit.Unix(), metadata.PollHoldUntil)

	// a limit further ahead than a streak can last is from a clock that went back, and a new streak begins
	setPollHold(t, fetch.metadataPath, time.Now().Add(time.Hour), time.Now().Add(-time.Second))
	before := time.Now()
	_, fromCache = fetch.run()
	assert.True(t, fromCache)
	assertNewPollHoldStreak(t, readMetadata(t, fetch.metadataPath), before, time.Now())

	// once the streak has reached its limit, the secrets are downloaded using v3
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	setPollHold(t, fetch.metadataPath, time.Now(), time.Now().Add(-time.Second))
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 3, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v3DownloadPath))
	assert.Equal(t, 1, stub.count(v4DownloadPath))
	// v3 returned the secrets that the poll etag is for, which is kept, without the streak
	metadata = readMetadata(t, fetch.metadataPath)
	assert.Equal(t, pollETagA, metadata.PollETag)
	assert.Zero(t, metadata.PollHoldLimit)
	assert.Zero(t, metadata.PollHoldUntil)

	// the next hold begins a new streak
	before = time.Now()
	_, fromCache = fetch.run()
	assert.True(t, fromCache)
	assert.Equal(t, 4, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v3DownloadPath))
	assertNewPollHoldStreak(t, readMetadata(t, fetch.metadataPath), before, time.Now())
}

func TestFetchSecretsPollHoldNotSaved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory permissions don't stop the write")
	}

	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	metadataDir := t.TempDir()
	fetch.metadataPath = filepath.Join(metadataDir, "metadata")
	fetch.run()

	// the metadata file can still be read
	assert.NoError(t, os.Chmod(metadataDir, 0500))
	t.Cleanup(func() { _ = os.Chmod(metadataDir, 0700) })
	stub.handle(pollPath, respondHold(http.StatusServiceUnavailable, "60"))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 1, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v3DownloadPath))
	assert.Zero(t, readMetadata(t, fetch.metadataPath).PollHoldUntil)
}

func TestFetchSecretsPollEndsHold(t *testing.T) {
	testCases := map[string]http.HandlerFunc{
		"not modified": respond(http.StatusNotModified, ""),
		"changed":      respond(http.StatusOK, ""),
		"unavailable":  respond(http.StatusServiceUnavailable, ""),
	}

	for name, poll := range testCases {
		t.Run(name, func(t *testing.T) {
			stub := newStubAPI(t)
			stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
			fetch := newSecretsFetch(t, stub.URL)
			fetch.run()

			// the downloads that follow write nothing
			stub.handle(pollPath, poll)
			stub.handle(v4DownloadPath, http.NotFound)
			stub.handle(v3DownloadPath, respond(http.StatusNotModified, ""))
			setPollHold(t, fetch.metadataPath, time.Now().Add(5*time.Minute), time.Now().Add(-time.Second))
			fetch.run()
			assert.Equal(t, 1, stub.count(pollPath))
			metadata := readMetadata(t, fetch.metadataPath)
			assert.Equal(t, pollETagA, metadata.PollETag)
			assert.Zero(t, metadata.PollHoldLimit)
			assert.Zero(t, metadata.PollHoldUntil)
		})
	}
}

func TestFetchSecretsReadonlyFallbackDoesNotHold(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()
	metadataFile := readFile(t, fetch.metadataPath)

	// with nowhere to remember the hold, its streak could never end, so the secrets are downloaded using v3
	fetch.fallbackOpts.Readonly = true
	stub.handle(pollPath, respondHold(http.StatusServiceUnavailable, "60"))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 1, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v4DownloadPath))
	assert.Equal(t, 1, stub.count(v3DownloadPath))
	assert.Equal(t, metadataFile, readFile(t, fetch.metadataPath))

	// nor is a hold saved by a fetch that could write the metadata file
	fetch.fallbackOpts.Readonly = false
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	fetch.run()
	assert.NotZero(t, readMetadata(t, fetch.metadataPath).PollHoldUntil)
	fetch.fallbackOpts.Readonly = true
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 3, stub.count(pollPath))
}

// a fetch made because the secrets have changed, as when watching them, gets the new secrets
func TestFetchSecretsWithoutPollHold(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()
	metadataFile := readFile(t, fetch.metadataPath)

	// the hold the poll service asks for leaves the fetch to v3, like a failure, and isn't remembered
	fetch.allowPollHold = false
	stub.handle(pollPath, respondHold(http.StatusServiceUnavailable, "60"))
	stub.handle(v3DownloadPath, respond(http.StatusNotModified, ""))
	fetch.run()
	assert.Equal(t, 1, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v3DownloadPath))
	assert.Equal(t, metadataFile, readFile(t, fetch.metadataPath))

	// a saved hold isn't honored either
	fetch.allowPollHold = true
	fetch.run()
	assert.NotZero(t, readMetadata(t, fetch.metadataPath).PollHoldUntil)
	fetch.allowPollHold = false
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"2"}`))
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 3, stub.count(pollPath))
	assert.Equal(t, 2, stub.count(v3DownloadPath))
}

func TestFetchSecretsPollHoldTooFarAhead(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()

	// a hold can be saved for as long as the streak's limit, which is up to MaxPollHold and the jitter ahead
	setPollHold(t, fetch.metadataPath, time.Now().Add(19*time.Minute), time.Now().Add(19*time.Minute))
	fetch.run()
	assert.Equal(t, 0, stub.count(pollPath))

	// any further ahead is from a clock that went back since the hold was saved
	setPollHold(t, fetch.metadataPath, time.Now().Add(21*time.Minute), time.Now().Add(21*time.Minute))
	_, fromCache := fetch.run()
	assert.True(t, fromCache)
	assert.Equal(t, 1, stub.count(pollPath))
}

func TestFetchSecretsDownloadsWhenCacheIsNotPollable(t *testing.T) {
	testCases := map[string]func(t *testing.T, fetch *secretsFetch){
		"fallback file is missing": func(t *testing.T, fetch *secretsFetch) {
			assert.NoError(t, os.Remove(fetch.fallbackOpts.Path))
		},
		"fallback file is unreadable": func(t *testing.T, fetch *secretsFetch) {
			assert.NoError(t, os.Remove(fetch.fallbackOpts.Path))
			assert.NoError(t, os.Mkdir(fetch.fallbackOpts.Path, 0700))
		},
		"fallback file fails to decrypt": func(t *testing.T, fetch *secretsFetch) {
			fetch.fallbackOpts.Passphrase = "other passphrase"
		},
		"fallback file was written by another fetch": func(t *testing.T, fetch *secretsFetch) {
			encrypted, err := crypto.Encrypt(fetch.fallbackOpts.Passphrase, []byte(`{"SECRET":"other"}`), "base64")
			assert.NoError(t, err)
			assert.NoError(t, utils.WriteFile(fetch.fallbackOpts.Path, []byte(encrypted), utils.RestrictedFilePerms()))
		},
		"metadata has no hash of the fallback file": func(t *testing.T, fetch *secretsFetch) {
			metadata := readFile(t, fetch.metadataPath)
			hash := fmt.Sprintf("hash: %s\n", crypto.Hash(readFile(t, fetch.fallbackOpts.Path)))
			assert.Contains(t, metadata, hash)
			assert.NoError(t, utils.WriteFile(fetch.metadataPath, []byte(strings.Replace(metadata, hash, "", 1)), utils.RestrictedFilePerms()))
		},
		"api host differs": func(t *testing.T, fetch *secretsFetch) {
			// the poll would send the first host's poll etag here
			other := newStubAPI(t)
			other.handle(pollPath, respond(http.StatusNotModified, ""))
			other.handle(v4DownloadPath, v4Download(pollETagB, `{"SECRET":"2"}`))
			fetch.localConfig.APIHost.Value = other.URL
			t.Cleanup(func() { assert.Equal(t, 0, other.count(pollPath)) })
		},
		"tls verification differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.localConfig.VerifyTLS.Value = "false"
		},
		"token differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.localConfig.Token.Value = "other token"
		},
		"project differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.localConfig.EnclaveProject.Value = "other project"
		},
		"config differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.localConfig.EnclaveConfig.Value = "other config"
		},
		"format differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.format = models.ENV
		},
		"secrets subset differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.secretNames = []string{"SECRET"}
		},
		"dynamic secrets ttl differs": func(t *testing.T, fetch *secretsFetch) {
			fetch.dynamicSecretsTTL = time.Hour
		},
	}

	for name, invalidate := range testCases {
		t.Run(name, func(t *testing.T) {
			stub := newStubAPI(t)
			stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
			// the poll would call the cached secrets current
			stub.handle(pollPath, respond(http.StatusNotModified, ""))
			fetch := newSecretsFetch(t, stub.URL)
			fetch.run()

			invalidate(t, &fetch)
			stub.handle(v4DownloadPath, v4Download(pollETagB, `{"SECRET":"2"}`))
			secrets, fromCache := fetch.run()
			assert.Equal(t, `{"SECRET":"2"}`, secrets)
			assert.False(t, fromCache)
			assert.Equal(t, 0, stub.count(pollPath))
		})
	}
}

// the server sends no poll etag with dynamic secrets, whose leases a second download would issue again
func TestFetchSecretsV4DownloadWithoutPollETag(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download("", `{"SECRET":"1"}`))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)

	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, 1, stub.count(v4DownloadPath))
	assert.Equal(t, 0, stub.count(v3DownloadPath))
	cache, err := SecretsCacheFileBytes(fetch.fallbackOpts.Path, fetch.fallbackOpts.Passphrase)
	assert.True(t, err.IsNil())
	assert.Equal(t, `{"SECRET":"1"}`, string(cache))

	// there's no poll etag to poll with, so the next fetch downloads again
	fetch.run()
	assert.Equal(t, 2, stub.count(v4DownloadPath))
	assert.Equal(t, 0, stub.count(v3DownloadPath))
	assert.Equal(t, 0, stub.count(pollPath))
}

func TestFetchSecretsV4DownloadOfNoSecrets(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{}`))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)

	secrets, _ := fetch.run()
	assert.Equal(t, `{}`, secrets)
	assert.Equal(t, 0, stub.count(v3DownloadPath))
}

func TestFetchSecretsV4DownloadUnusable(t *testing.T) {
	testCases := map[string]struct {
		v4     http.HandlerFunc
		format models.SecretsFormat
	}{
		"no v4":                     {v4: http.NotFound},
		"no content":                {v4: respond(http.StatusNoContent, "")},
		"not modified":              {v4: respond(http.StatusNotModified, "")},
		"server error":              {v4: respond(http.StatusServiceUnavailable, "")},
		"redirect":                  {v4: http.RedirectHandler(redirectedPath, http.StatusFound).ServeHTTP},
		"proxy's page":              {v4: respondAs("text/html", "<html>Sign in to continue</html>")},
		"proxy's page, raw format":  {v4: respondAs("text/html", "<html>Sign in to continue</html>"), format: models.ENV},
		"json that isn't secrets":   {v4: respondAs("application/json", `{"error":{"message":"Sign in to continue"}}`)},
		"json that isn't an object": {v4: respondAs("application/json", "null")},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			stub := newStubAPI(t)
			fetch := newSecretsFetch(t, stub.URL)
			fetch.format = testCase.format
			stub.handle(v4DownloadPath, testCase.v4)
			// a download that followed a redirect would send the token here, as it's the same host, and cache the answer
			stub.handle(redirectedPath, v4Download(pollETagA, `{"SECRET":"redirected"}`))
			// nothing is written from the response that was turned down
			var writtenBeforeV3 atomic.Bool
			stub.handle(v3DownloadPath, func(w http.ResponseWriter, r *http.Request) {
				if _, err := os.Stat(fetch.fallbackOpts.Path); err == nil {
					writtenBeforeV3.Store(true)
				}
				v3Download("v3-etag", `{"SECRET":"1"}`)(w, r)
			})

			secrets, fromCache := fetch.run()
			assert.Equal(t, `{"SECRET":"1"}`, secrets)
			assert.False(t, fromCache)
			assert.False(t, writtenBeforeV3.Load())
			// v3 is the one that retries
			assert.Equal(t, 1, stub.count(v4DownloadPath))
			assert.Equal(t, 0, stub.count(redirectedPath))

			cache, err := SecretsCacheFileBytes(fetch.fallbackOpts.Path, fetch.fallbackOpts.Passphrase)
			assert.True(t, err.IsNil())
			assert.Equal(t, `{"SECRET":"1"}`, string(cache))

			// nothing is remembered about the failure, so v4 is tried again
			secrets, fromCache = fetch.run()
			assert.Equal(t, `{"SECRET":"1"}`, secrets)
			assert.True(t, fromCache)
			assert.Equal(t, 2, stub.count(v4DownloadPath))
			assert.Equal(t, []string{"", "v3-etag"}, stub.ifNoneMatch(v3DownloadPath))
			assert.Equal(t, 0, stub.count(pollPath))
		})
	}
}

// the requests v3 receives and the files written are the ones made before the CLI knew of v4
func TestFetchSecretsV3OnlyServer(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v3DownloadPath, v3Download("v3-etag-1", `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)

	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.False(t, fromCache)
	fallbackFile := readFile(t, fetch.fallbackOpts.Path)
	metadataFile := readFile(t, fetch.metadataPath)
	assert.Equal(t, fmt.Sprintf("version: \"1\"\netag: v3-etag-1\nhash: %s\n", crypto.Hash(fallbackFile)), metadataFile)

	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.True(t, fromCache)
	assert.Equal(t, fallbackFile, readFile(t, fetch.fallbackOpts.Path))
	assert.Equal(t, metadataFile, readFile(t, fetch.metadataPath))

	stub.handle(v3DownloadPath, v3Download("v3-etag-2", `{"SECRET":"2"}`))
	secrets, fromCache = fetch.run()
	assert.Equal(t, `{"SECRET":"2"}`, secrets)
	assert.False(t, fromCache)
	assert.Equal(t, fmt.Sprintf("version: \"1\"\netag: v3-etag-2\nhash: %s\n", crypto.Hash(readFile(t, fetch.fallbackOpts.Path))), readFile(t, fetch.metadataPath))

	const uri = "/v3/configs/config/secrets/download?config=config&format=json&include_dynamic_secrets=true&project=project"
	var v3Requests []string
	for _, r := range stub.requestsTo(v3DownloadPath) {
		v3Requests = append(v3Requests, fmt.Sprintf("%s %s %s %q", r.Method, r.RequestURI, r.Header.Get("Authorization"), r.Header.Get("If-None-Match")))
	}
	assert.Equal(t, []string{
		"GET " + uri + ` Bearer token ""`,
		"GET " + uri + ` Bearer token "v3-etag-1"`,
		"GET " + uri + ` Bearer token "v3-etag-1"`,
	}, v3Requests)

	// each fetch costs one failed v4 download and nothing else
	assert.Equal(t, 3, stub.count(v4DownloadPath))
	assert.Equal(t, 0, stub.count(pollPath))
}

func TestFetchSecretsSkipsV4WhenNotCaching(t *testing.T) {
	testCases := map[string]func(fetch *secretsFetch){
		"cache is disabled": func(fetch *secretsFetch) {
			fetch.enableCache = false
		},
		"fallback file is read only": func(fetch *secretsFetch) {
			fetch.fallbackOpts.Readonly = true
		},
	}

	for name, configure := range testCases {
		t.Run(name, func(t *testing.T) {
			stub := newStubAPI(t)
			stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
			fetch := newSecretsFetch(t, stub.URL)
			fetch.run()

			// a v4 download whose poll etag can't be stored would be made in full on every fetch
			stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
			configure(&fetch)
			secrets, _ := fetch.run()
			assert.Equal(t, `{"SECRET":"1"}`, secrets)
			assert.Equal(t, 1, stub.count(v4DownloadPath))
			assert.Equal(t, 2, stub.count(v3DownloadPath))
		})
	}
}

func TestFetchSecretsReadonlyFallbackPolls(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	stub.handle(pollPath, respond(http.StatusNotModified, ""))
	fetch := newSecretsFetch(t, stub.URL)
	fetch.run()

	fetch.fallbackOpts.Readonly = true
	secrets, fromCache := fetch.run()
	assert.Equal(t, `{"SECRET":"1"}`, secrets)
	assert.True(t, fromCache)
	assert.Equal(t, 1, stub.count(pollPath))
	assert.Equal(t, 1, stub.count(v4DownloadPath))
}

func TestFetchSecretsDoesNotLogPollETag(t *testing.T) {
	stub := newStubAPI(t)
	stub.handle(v4DownloadPath, v4Download(pollETagA, `{"SECRET":"1"}`))
	stub.handle(v3DownloadPath, v3Download("v3-etag", `{"SECRET":"1"}`))
	fetch := newSecretsFetch(t, stub.URL)

	output, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, debug := os.Stdout, os.Stderr, utils.Debug
	os.Stdout, os.Stderr, utils.Debug = output, output, true
	defer func() {
		os.Stdout, os.Stderr, utils.Debug = stdout, stderr, debug
		// windows can't remove the temp dir while the file is open
		_ = output.Close()
	}()

	polls := []http.HandlerFunc{
		respond(http.StatusNotModified, ""),
		respond(http.StatusOK, ""),
		// an error message from the server could repeat the poll etag
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			respond(http.StatusServiceUnavailable, `{"messages":[`+r.Header.Get("If-None-Match")+`],"success":false}`)(w, r)
		},
		http.RedirectHandler("/"+pollETagA, http.StatusFound).ServeHTTP,
		respondHold(http.StatusServiceUnavailable, "60"),
	}
	for _, poll := range polls {
		// download using v4, so that the next fetch polls
		_ = os.Remove(fetch.metadataPath)
		fetch.run()
		stub.handle(pollPath, poll)
		fetch.run()
	}
	assert.Equal(t, len(polls), stub.count(pollPath))

	logged := readFile(t, output.Name())
	assert.Contains(t, logged, "Debug:")
	assert.NotContains(t, logged, pollETagA)
}
