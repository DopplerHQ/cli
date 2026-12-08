/*
Copyright © 2019 Doppler <support@doppler.com>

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
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DopplerHQ/cli/pkg/models"
	"github.com/DopplerHQ/cli/pkg/utils"
	"github.com/DopplerHQ/cli/pkg/version"
)

// Error API errors
type Error struct {
	Err     error
	Message string
	Code    int
}

// Unwrap get the original error
func (e *Error) Unwrap() error { return e.Err }

// IsNil whether the error is nil
func (e *Error) IsNil() bool { return e.Err == nil && e.Message == "" }

func apiKeyHeader(apiKey string) map[string]string {
	return map[string]string{"Authorization": fmt.Sprintf("Bearer %s", apiKey)}
}

// GenerateAuthCode generate an auth code
func GenerateAuthCode(host string, verifyTLS bool, hostname string, os string, arch string) (map[string]interface{}, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "hostname", Value: hostname})
	params = append(params, queryParam{Key: "version", Value: version.ProgramVersion})
	params = append(params, queryParam{Key: "os", Value: os})
	params = append(params, queryParam{Key: "arch", Value: arch})

	url, err := generateURL(host, "/v3/auth/cli/generate/2", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}
	statusCode, _, response, err := GetRequest(url, verifyTLS, nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch auth code", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return result, Error{}
}

// GetAuthToken get an auth token
func GetAuthToken(host string, verifyTLS bool, code string) (map[string]interface{}, Error) {
	reqBody := map[string]interface{}{}
	reqBody["code"] = code
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid auth code"}
	}

	url, err := generateURL(host, "/v3/auth/cli/authorize", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, nil, body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch auth token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch auth token", Code: statusCode}
	}

	return result, Error{}
}

// RollAuthToken roll an auth token
func RollAuthToken(host string, verifyTLS bool, token string) (map[string]interface{}, Error) {
	reqBody := map[string]interface{}{}
	reqBody["token"] = token
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid auth token"}
	}

	url, err := generateURL(host, "/v3/auth/cli/roll", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, nil, body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to roll auth token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return result, Error{}
}

// RevokeAuthToken revoke an auth token
func RevokeAuthToken(host string, verifyTLS bool, token string) (map[string]interface{}, Error) {
	reqBody := map[string]interface{}{}
	reqBody["token"] = token
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid auth token"}
	}

	url, err := generateURL(host, "/v3/auth/cli/revoke", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, nil, body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to revoke auth token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return result, Error{}
}

// GetOIDCAuthToken get a short lived service account identity auth token from an OIDC token
func GetOIDCAuthToken(host string, verifyTLS bool, identityId string, oidcJWT string) (map[string]interface{}, Error) {
	reqBody := map[string]interface{}{}
	reqBody["identity"] = identityId
	reqBody["token"] = oidcJWT
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid OIDC auth token"}
	}

	url, err := generateURL(host, "/v3/auth/oidc", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, nil, body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate auth token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse auth token", Code: statusCode}
	}

	return result, Error{}
}

// RevokeIdentityAuthToken revoke a short lived service account identity auth token
func RevokeIdentityAuthToken(host string, verifyTLS bool, token string) Error {
	reqBody := map[string]interface{}{}
	reqBody["token"] = token
	body, err := json.Marshal(reqBody)
	if err != nil {
		return Error{Err: err, Message: "Invalid identity auth token"}
	}

	url, err := generateURL(host, "/v3/auth/revoke", nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, _, err := PostRequest(url, verifyTLS, nil, body)
	if err != nil {
		return Error{Err: err, Message: "Unable to revoke auth token", Code: statusCode}
	}

	return Error{}
}

// WatchSecrets for any changes
func WatchSecrets(host string, verifyTLS bool, apiKey string, project string, config string, handler func([]byte)) (int, http.Header, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/secrets/watch", params)
	if err != nil {
		return 0, nil, Error{Err: err, Message: "Unable to generate url"}
	}

	headers := apiKeyHeader(apiKey)
	headers["Cache-Control"] = "no-cache"
	headers["Accept"] = "text/event-stream"
	headers["Connection"] = "keep-alive"

	req, err := http.NewRequest("GET", url.String(), nil)
	if err != nil {
		return 0, nil, Error{Err: err, Message: "Unable to submit request"}
	}

	for key, value := range headers {
		req.Header.Set(key, value)
	}

	statusCode, respHeaders, err := performSSERequest(req, verifyTLS, handler)
	if err != nil {
		return statusCode, respHeaders, Error{Err: err, Message: "Unable to perform request", Code: statusCode}
	}

	return statusCode, respHeaders, Error{}
}

// pollTimeout is short so that a poll that hangs can't stall fetching secrets
var pollTimeout = 2 * time.Second

// maxPollRetryAfter is the longest a poll service can ask for a hold to last
const maxPollRetryAfter = 15 * time.Minute

// PollResult whether secrets have changed
type PollResult int

const (
	// PollUnavailable the poll failed, which says nothing about the secrets
	PollUnavailable PollResult = iota
	PollCurrent
	PollChanged
	// PollHold the poll service asks to keep the cached secrets, without a download, until it's polled again
	PollHold
)

// noRedirects has a client return a redirect as the response, in place of following it
func noRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// PollSecretsChange since the download that returned the specified poll etag. A hold comes with how long to wait before polling again
func PollSecretsChange(host string, verifyTLS bool, pollETag string) (PollResult, time.Duration, Error) {
	url, err := generateURL(host, "/v4/secrets/poll", nil)
	if err != nil {
		return PollUnavailable, 0, Error{Err: err, Message: "Unable to generate url"}
	}

	req, err := http.NewRequest("GET", url.String(), nil)
	if err != nil {
		return PollUnavailable, 0, Error{Err: err, Message: "Unable to submit request"}
	}

	req.Header.Set("If-None-Match", strconv.Quote(pollETag))
	req.Header.Set("Cache-Control", "no-store")

	// a redirect would send the poll etag to another origin, whose answer would then be trusted
	client := &http.Client{Timeout: pollTimeout, CheckRedirect: noRedirects}
	// a poll shouldn't take longer than other requests are allowed to. a timeout of zero or less would mean no limit
	if UseTimeout && TimeoutDuration > 0 && TimeoutDuration < pollTimeout {
		client.Timeout = TimeoutDuration
	}

	// the response has no body, and its status is the answer
	response, err := request(req, verifyTLS, client, 1, false)
	if response == nil {
		return PollUnavailable, 0, Error{Err: err, Message: "Unable to poll for secrets changes"}
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			utils.LogDebug(closeErr.Error())
		}
	}()

	switch response.StatusCode {
	case http.StatusNotModified:
		return PollCurrent, 0, Error{}
	case http.StatusOK:
		return PollChanged, 0, Error{}
	case http.StatusServiceUnavailable, http.StatusTooManyRequests:
		// without a number of seconds to wait, this is a failure like any other
		if retryAfter, ok := pollRetryAfter(response.Header.Get("Retry-After")); ok {
			return PollHold, retryAfter, Error{}
		}
	}

	return PollUnavailable, 0, Error{Err: fmt.Errorf("Request failed with HTTP %d", response.StatusCode), Message: "Unable to poll for secrets changes", Code: response.StatusCode}
}

// pollRetryAfter parses a Retry-After of delta-seconds, clamped to between a second and maxPollRetryAfter. an HTTP-date isn't accepted
func pollRetryAfter(value string) (time.Duration, bool) {
	seconds, err := strconv.ParseUint(value, 10, 64)
	// a number too large to parse is still a number of seconds
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	if seconds > uint64(maxPollRetryAfter/time.Second) {
		return maxPollRetryAfter, true
	}
	return max(time.Duration(seconds)*time.Second, time.Second), true
}

// secretsDownloadURL for the v3 and v4 downloads, which take the same params
func secretsDownloadURL(host string, uri string, project string, config string, format models.SecretsFormat, nameTransformer *models.SecretsNameTransformer, dynamicSecretsTTL time.Duration, secrets []string) (*url.URL, error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	params = append(params, queryParam{Key: "format", Value: format.String()})
	params = append(params, queryParam{Key: "include_dynamic_secrets", Value: "true"})
	if len(secrets) > 0 {
		params = append(params, queryParam{Key: "secrets", Value: strings.Join(secrets, ",")})
	}

	if dynamicSecretsTTL > 0 {
		ttlSeconds := int(dynamicSecretsTTL.Seconds())
		params = append(params, queryParam{Key: "dynamic_secrets_ttl_sec", Value: strconv.Itoa(ttlSeconds)})
	}
	if nameTransformer != nil {
		params = append(params, queryParam{Key: "name_transformer", Value: nameTransformer.Type})
	}

	return generateURL(host, uri, params)
}

// DownloadSecrets for specified project and config
func DownloadSecrets(host string, verifyTLS bool, apiKey string, project string, config string, format models.SecretsFormat, nameTransformer *models.SecretsNameTransformer, etag string, dynamicSecretsTTL time.Duration, secrets []string) (int, http.Header, []byte, Error) {
	headers := apiKeyHeader(apiKey)
	if etag != "" {
		headers["If-None-Match"] = etag
	}

	url, err := secretsDownloadURL(host, "/v3/configs/config/secrets/download", project, config, format, nameTransformer, dynamicSecretsTTL, secrets)
	if err != nil {
		return 0, nil, nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, respHeaders, response, err := GetRequest(url, verifyTLS, headers)
	if err != nil {
		return statusCode, respHeaders, nil, Error{Err: err, Message: "Unable to download secrets", Code: statusCode}
	}

	return statusCode, respHeaders, response, Error{}
}

// DownloadSecretsV4 for specified project and config, along with the poll etag to pass to PollSecretsChange, if any.
// A failure is recovered from with DownloadSecrets, which does the retrying, so a single attempt is made
func DownloadSecretsV4(host string, verifyTLS bool, apiKey string, project string, config string, format models.SecretsFormat, nameTransformer *models.SecretsNameTransformer, dynamicSecretsTTL time.Duration, secrets []string) ([]byte, string, Error) {
	url, err := secretsDownloadURL(host, "/v4/configs/config/secrets/download", project, config, format, nameTransformer, dynamicSecretsTTL, secrets)
	if err != nil {
		return nil, "", Error{Err: err, Message: "Unable to generate url"}
	}

	req, err := http.NewRequest("GET", url.String(), nil)
	if err != nil {
		return nil, "", Error{Err: err, Message: "Unable to submit request"}
	}

	for key, value := range apiKeyHeader(apiKey) {
		req.Header.Set(key, value)
	}

	// a redirect to the same host would be sent the token, even over http, and its answer would then be cached
	client := timeoutClient()
	client.CheckRedirect = noRedirects

	statusCode, respHeaders, response, err := readResponse(request(req, verifyTLS, client, 1, false))
	if err != nil {
		return nil, "", Error{Err: err, Message: "Unable to download secrets", Code: statusCode}
	}

	// a 200 can come from something other than the API (a proxy's login page, say), and any other status
	// (a 204 or a 304, say) has no secrets. the API sends its formats as json or as plain text
	mediaType, _, _ := mime.ParseMediaType(respHeaders.Get("Content-Type"))
	isDownload := statusCode == http.StatusOK && (mediaType == "application/json" || mediaType == "text/plain")
	if isDownload && format == models.JSON {
		// null parses too, and leaves no object
		var secrets map[string]string
		isDownload = json.Unmarshal(response, &secrets) == nil && secrets != nil
	}
	if !isDownload {
		return nil, "", Error{Err: errors.New("Response is not a secrets download"), Message: "Unable to download secrets", Code: statusCode}
	}

	// there's no poll etag when the secrets include dynamic secrets, or when the API was unable to store one
	return response, respHeaders.Get("X-Poll-ETag"), Error{}
}

// GetSecrets for specified project and config
func GetSecrets(host string, verifyTLS bool, apiKey string, project string, config string, secrets []string, includeDynamicSecrets bool, dynamicSecretsTTL time.Duration) ([]byte, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	params = append(params, queryParam{Key: "include_dynamic_secrets", Value: strconv.FormatBool(includeDynamicSecrets)})

	if secrets != nil {
		params = append(params, queryParam{Key: "secrets", Value: strings.Join(secrets, ",")})
	}

	if dynamicSecretsTTL > 0 {
		ttlSeconds := int(dynamicSecretsTTL.Seconds())
		params = append(params, queryParam{Key: "dynamic_secrets_ttl_sec", Value: strconv.Itoa(ttlSeconds)})
	}

	url, err := generateURL(host, "/v3/configs/config/secrets", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	headers := apiKeyHeader(apiKey)
	headers["Accept"] = "application/json"
	statusCode, _, response, err := GetRequest(url, verifyTLS, headers)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch secrets", Code: statusCode}
	}

	return response, Error{}
}

// SetSecrets for specified project and config
func SetSecrets(host string, verifyTLS bool, apiKey string, project string, config string, secrets map[string]interface{}, changeRequests []models.ChangeRequest) (map[string]models.ComputedSecret, Error) {
	reqBody := map[string]interface{}{}
	if changeRequests != nil {
		reqBody["change_requests"] = changeRequests
	} else {
		reqBody["secrets"] = secrets
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid secrets"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/secrets", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to set secrets", Code: statusCode}
	}

	var result models.APISecretResponse
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return models.ConvertAPIToComputedSecrets(result.Secrets), Error{}
}

// Set Secret Note for specified project and config
// This is deprecated in favor of SetSecretNoteViaProject
func SetSecretNoteViaConfig(host string, verifyTLS bool, apiKey string, project string, config string, secret string, note string) (models.SecretNote, Error) {
	body, err := json.Marshal(models.SecretNote{Secret: secret, Note: note})
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Invalid secret note"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/secrets/note", params)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to set secret note", Code: statusCode}
	}

	var secretNote models.SecretNote
	err = json.Unmarshal(response, &secretNote)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return secretNote, Error{}
}

// Set Secret Note for specified project
func SetSecretNoteViaProject(host string, verifyTLS bool, apiKey string, project string, secret string, note string) (models.SecretNote, Error) {
	body, err := json.Marshal(models.SecretNote{Secret: secret, Note: note})
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Invalid secret note"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})

	url, err := generateURL(host, "/v3/projects/project/note", params)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to set secret note", Code: statusCode}
	}

	var secretNote models.SecretNote
	err = json.Unmarshal(response, &secretNote)
	if err != nil {
		return models.SecretNote{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return secretNote, Error{}
}

// GetSecretNames for specified project and config
func GetSecretNames(host string, verifyTLS bool, apiKey string, project string, config string, includeDynamicSecrets bool) ([]string, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	params = append(params, queryParam{Key: "include_dynamic_secrets", Value: strconv.FormatBool(includeDynamicSecrets)})

	url, err := generateURL(host, "/v3/configs/config/secrets/names", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch secret names", Code: statusCode}
	}

	var result struct {
		Names []string `json:"names"`
	}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return result.Names, Error{}
}

// UploadSecrets for specified project and config
func UploadSecrets(host string, verifyTLS bool, apiKey string, project string, config string, secrets string) (map[string]models.ComputedSecret, Error) {
	reqBody := map[string]interface{}{}
	reqBody["file"] = secrets
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid file"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/secrets/upload", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to upload secrets", Code: statusCode}
	}

	var result models.APISecretResponse
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return models.ConvertAPIToComputedSecrets(result.Secrets), Error{}
}

// GetWorkplaceSettings get specified workplace settings
func GetWorkplaceSettings(host string, verifyTLS bool, apiKey string) (models.WorkplaceSettings, Error) {
	url, err := generateURL(host, "/v3/workplace", nil)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to fetch workplace settings", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	workplace, ok := result["workplace"].(map[string]interface{})
	if !ok {
		return models.WorkplaceSettings{}, Error{Err: fmt.Errorf("Unexpected type parsing WorkplaceSettings, expected map[string]interface{}, got %T", result["workplace"]), Message: "Unable to parse API response", Code: statusCode}
	}
	settings := models.ParseWorkplaceSettings(workplace)
	return settings, Error{}
}

// SetWorkplaceSettings set workplace settings
func SetWorkplaceSettings(host string, verifyTLS bool, apiKey string, values models.WorkplaceSettings) (models.WorkplaceSettings, Error) {
	body, err := json.Marshal(values)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Invalid workplace settings"}
	}

	url, err := generateURL(host, "/v3/workplace", nil)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to update workplace settings", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.WorkplaceSettings{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	workplace, ok := result["workplace"].(map[string]interface{})
	if !ok {
		return models.WorkplaceSettings{}, Error{Err: fmt.Errorf("Unexpected type parsing WorkplaceSettings, expected map[string]interface{}, got %T", result["workplace"]), Message: "Unable to parse API response", Code: statusCode}
	}
	settings := models.ParseWorkplaceSettings(workplace)
	return settings, Error{}
}

// GetTags get workplace tags
func GetTags(host string, verifyTLS bool, apiKey string) ([]models.TagInfo, Error) {
	url, err := generateURL(host, "/v3/workplace/tags", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch tags", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var info []models.TagInfo
	for _, tag := range result["tags"].([]interface{}) {
		tag, ok := tag.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for tag, expected map[string]interface{}, got %T", tag), Message: "Unable to parse API response", Code: statusCode}
		}
		info = append(info, models.ParseTagInfo(tag))
	}
	return info, Error{}
}

// GetTag get specified workplace tag
func GetTag(host string, verifyTLS bool, apiKey string, tag string) (models.TagInfo, Error) {
	url, err := generateURL(host, fmt.Sprintf("/v3/workplace/tags/tag/%s", url.PathEscape(tag)), nil)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to fetch tag", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultTag, ok := result["tag"].(map[string]interface{})
	if !ok {
		return models.TagInfo{}, Error{Err: fmt.Errorf("Unexpected type for tag, expected map[string]interface{}, got %T", result["tag"]), Message: "Unable to parse API response", Code: statusCode}
	}
	return models.ParseTagInfo(resultTag), Error{}
}

// CreateTag create a workplace tag
func CreateTag(host string, verifyTLS bool, apiKey string, name string, color string, slug string) (models.TagInfo, Error) {
	postBody := map[string]string{"name": name}
	if color != "" {
		postBody["color"] = color
	}
	if slug != "" {
		postBody["slug"] = slug
	}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Invalid tag info"}
	}

	url, err := generateURL(host, "/v3/workplace/tags", nil)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to create tag", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultTag, ok := result["tag"].(map[string]interface{})
	if !ok {
		return models.TagInfo{}, Error{Err: fmt.Errorf("Unexpected type for tag, expected map[string]interface{}, got %T", result["tag"]), Message: "Unable to parse API response", Code: statusCode}
	}
	return models.ParseTagInfo(resultTag), Error{}
}

// UpdateTag update a workplace tag's name and/or color
func UpdateTag(host string, verifyTLS bool, apiKey string, tag string, name string, color string) (models.TagInfo, Error) {
	postBody := map[string]string{}
	if name != "" {
		postBody["name"] = name
	}
	if color != "" {
		postBody["color"] = color
	}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Invalid tag info"}
	}

	url, err := generateURL(host, fmt.Sprintf("/v3/workplace/tags/tag/%s", url.PathEscape(tag)), nil)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PatchRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to update tag", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.TagInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultTag, ok := result["tag"].(map[string]interface{})
	if !ok {
		return models.TagInfo{}, Error{Err: fmt.Errorf("Unexpected type for tag, expected map[string]interface{}, got %T", result["tag"]), Message: "Unable to parse API response", Code: statusCode}
	}
	return models.ParseTagInfo(resultTag), Error{}
}

// DeleteTag delete a workplace tag
func DeleteTag(host string, verifyTLS bool, apiKey string, tag string) Error {
	url, err := generateURL(host, fmt.Sprintf("/v3/workplace/tags/tag/%s", url.PathEscape(tag)), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, _, err := DeleteRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to delete tag", Code: statusCode}
	}

	return Error{}
}

// GetProjects get projects
func GetProjects(host string, verifyTLS bool, apiKey string, page int, number int) ([]models.ProjectInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "page", Value: strconv.Itoa(page)})
	params = append(params, queryParam{Key: "per_page", Value: strconv.Itoa(number)})

	url, err := generateURL(host, "/v3/projects", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch projects", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var info []models.ProjectInfo
	for _, project := range result["projects"].([]interface{}) {
		project, ok := project.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for project, expected map[string]interface{}, got %T", project), Message: "Unable to parse API response", Code: statusCode}
		}
		projectInfo := models.ParseProjectInfo(project)
		info = append(info, projectInfo)
	}
	return info, Error{}
}

// GetProject get specified project
func GetProject(host string, verifyTLS bool, apiKey string, project string) (models.ProjectInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})

	url, err := generateURL(host, "/v3/projects/project", params)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to fetch project", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultProject, ok := result["project"].(map[string]interface{})
	if !ok {
		return models.ProjectInfo{}, Error{Err: fmt.Errorf("Unexpected type for project, expected map[string]interface{}, got %T", result["project"]), Message: "Unable to parse API response", Code: statusCode}
	}
	projectInfo := models.ParseProjectInfo(resultProject)
	return projectInfo, Error{}
}

// CreateProject create a project
func CreateProject(host string, verifyTLS bool, apiKey string, name string, description string) (models.ProjectInfo, Error) {
	postBody := map[string]string{"name": name, "description": description}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Invalid project info"}
	}

	url, err := generateURL(host, "/v3/projects", nil)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to create project", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultProject, ok := result["project"].(map[string]interface{})
	if !ok {
		return models.ProjectInfo{}, Error{Err: fmt.Errorf("Unexpected type for project, expected map[string]interface{}, got %T", result["project"]), Message: "Unable to parse API response", Code: statusCode}
	}
	projectInfo := models.ParseProjectInfo(resultProject)
	return projectInfo, Error{}
}

// UpdateProject update a project's name and (optional) description
func UpdateProject(host string, verifyTLS bool, apiKey string, project string, name string, description ...string) (models.ProjectInfo, Error) {
	postBody := map[string]string{"name": name}
	if len(description) > 0 {
		desc := description[0]
		postBody["description"] = desc
	}

	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Invalid project info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})

	url, err := generateURL(host, "/v3/projects/project", params)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to update project", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ProjectInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	resultProject, ok := result["project"].(map[string]interface{})
	if !ok {
		return models.ProjectInfo{}, Error{Err: fmt.Errorf("Unexpected type for project, expected map[string]interface{}, got %T", result["project"]), Message: "Unable to parse API response", Code: statusCode}
	}
	projectInfo := models.ParseProjectInfo(resultProject)
	return projectInfo, Error{}
}

// DeleteProject delete a project
func DeleteProject(host string, verifyTLS bool, apiKey string, project string) Error {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})

	url, err := generateURL(host, "/v3/projects/project", params)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := DeleteRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to delete project", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return Error{}
}

// GetEnvironments get environments
func GetEnvironments(host string, verifyTLS bool, apiKey string, project string, page int, number int) ([]models.EnvironmentInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "page", Value: strconv.Itoa(page)})
	params = append(params, queryParam{Key: "per_page", Value: strconv.Itoa(number)})

	url, err := generateURL(host, "/v3/environments", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch environments", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var info []models.EnvironmentInfo
	for _, environment := range result["environments"].([]interface{}) {
		environment, ok := environment.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for environment, expected map[string]interface{}, got %T", environment), Message: "Unable to parse API response", Code: statusCode}
		}
		environmentInfo := models.ParseEnvironmentInfo(environment)
		info = append(info, environmentInfo)
	}
	return info, Error{}
}

// GetEnvironment get specified environment
func GetEnvironment(host string, verifyTLS bool, apiKey string, project string, environment string) (models.EnvironmentInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "environment", Value: environment})

	url, err := generateURL(host, "/v3/environments/environment", params)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to fetch environment", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	environmentInfo, ok := result["environment"].(map[string]interface{})
	if !ok {
		return models.EnvironmentInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing environment, expected map[string]interface{}, got %T", result["environment"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseEnvironmentInfo(environmentInfo)
	return info, Error{}
}

// CreateEnvironment create an environment
func CreateEnvironment(host string, verifyTLS bool, apiKey string, project string, name string, slug string) (models.EnvironmentInfo, Error) {
	postBody := map[string]string{"project": project, "name": name, "slug": slug}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Invalid environment info"}
	}

	url, err := generateURL(host, "/v3/environments", nil)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to create environment", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	environmentInfo, ok := result["environment"].(map[string]interface{})
	if !ok {
		return models.EnvironmentInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing environment, expected map[string]interface{}, got %T", result["environment"]), Message: "Unable to parse API response", Code: statusCode}
	}

	info := models.ParseEnvironmentInfo(environmentInfo)

	return info, Error{}
}

// DeleteEnvironment delete an environment
func DeleteEnvironment(host string, verifyTLS bool, apiKey string, project string, environment string) Error {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "environment", Value: environment})

	url, err := generateURL(host, "/v3/environments/environment", params)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := DeleteRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to delete environment", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return Error{}
}

// RenameEnvironment rename an environment
func RenameEnvironment(host string, verifyTLS bool, apiKey string, project string, environment string, name string, slug string) (models.EnvironmentInfo, Error) {
	postBody := map[string]string{"project": project, "environment": environment}
	if name != "" {
		postBody["name"] = name
	}
	if slug != "" {
		postBody["slug"] = slug
	}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Invalid environment info"}
	}

	url, err := generateURL(host, "/v3/environments/environment", nil)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PutRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to rename environment", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.EnvironmentInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	environmentInfo, ok := result["environment"].(map[string]interface{})
	if !ok {
		return models.EnvironmentInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing environment, expected map[string]interface{}, got %T", result["environment"]), Message: "Unable to parse API response", Code: statusCode}
	}

	info := models.ParseEnvironmentInfo(environmentInfo)
	return info, Error{}
}

// GetConfigs get configs
func GetConfigs(host string, verifyTLS bool, apiKey string, project string, environment string, page int, number int) ([]models.ConfigInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "per_page", Value: strconv.Itoa(number)})
	params = append(params, queryParam{Key: "page", Value: strconv.Itoa(page)})
	if environment != "" {
		params = append(params, queryParam{Key: "environment", Value: environment})
	}

	url, err := generateURL(host, "/v3/configs", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch configs", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var info []models.ConfigInfo
	for _, config := range result["configs"].([]interface{}) {
		config, ok := config.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type parsing config, expected map[string]interface{}, got %T", config), Message: "Unable to parse API response", Code: statusCode}
		}
		configInfo := models.ParseConfigInfo(config)
		info = append(info, configInfo)
	}
	return info, Error{}
}

// GetConfig get a config
func GetConfig(host string, verifyTLS bool, apiKey string, project string, config string) (models.ConfigInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to fetch configs", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

func LivenessPing(host string, verifyTLS bool, apiKey string, project string, config string) (bool, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/ping", params)
	if err != nil {
		return false, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, _, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return false, Error{Err: err, Message: "Unable to liveness ping", Code: statusCode}
	}

	return true, Error{}
}

// CreateConfig create a config
func CreateConfig(host string, verifyTLS bool, apiKey string, project string, name string, environment string) (models.ConfigInfo, Error) {
	postBody := map[string]interface{}{"name": name, "environment": environment}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Invalid config info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})

	url, err := generateURL(host, "/v3/configs", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to create config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	config, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(config)
	return info, Error{}
}

// DeleteConfig delete a config
func DeleteConfig(host string, verifyTLS bool, apiKey string, project string, config string) Error {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config", params)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := DeleteRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to delete config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return Error{}
}

// LockConfig lock a config
func LockConfig(host string, verifyTLS bool, apiKey string, project string, config string) (models.ConfigInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/lock", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to lock config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

// UnlockConfig unlock a config
func UnlockConfig(host string, verifyTLS bool, apiKey string, project string, config string) (models.ConfigInfo, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/unlock", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to unlock config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

// CloneConfig clone a config
func CloneConfig(host string, verifyTLS bool, apiKey string, project string, config string, name string) (models.ConfigInfo, Error) {
	postBody := map[string]interface{}{"name": name}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Invalid config info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/clone", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to clone config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

// UpdateConfig update a config
func UpdateConfig(host string, verifyTLS bool, apiKey string, project string, config string, name string) (models.ConfigInfo, Error) {
	postBody := map[string]interface{}{"name": name}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Invalid config info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to update config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

func UpdateConfigInheritable(host string, verifyTLS bool, apiKey string, project string, config string, inheritable bool) (models.ConfigInfo, Error) {
	postBody := map[string]interface{}{"inheritable": inheritable}
	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Invalid config info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/inheritable", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to update config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

func UpdateConfigInherits(host string, verifyTLS bool, apiKey string, project string, config string, inherits string) (models.ConfigInfo, Error) {
	inheritsObj := []models.ConfigDescriptor{}

	if len(inherits) > 0 {
		configDescriptors := strings.Split(inherits, ",")
		for _, cd := range configDescriptors {
			parts := strings.Split(cd, ".")
			if len(parts) != 2 {
				return models.ConfigInfo{}, Error{Message: "Config descriptors must match the format \"project.config\""}
			}
			inheritsObj = append(inheritsObj, models.ConfigDescriptor{Project: parts[0], Config: parts[1]})
		}
	}

	postBody := map[string]interface{}{"inherits": inheritsObj}
	body, err := json.Marshal(postBody)

	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Invalid config info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/inherits", params)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to update config", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	configInfo, ok := result["config"].(map[string]interface{})
	if !ok {
		return models.ConfigInfo{}, Error{Err: fmt.Errorf("Unexpected type parsing config info, expected map[string]interface{}, got %T", result["config"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigInfo(configInfo)
	return info, Error{}
}

// GetActivityLogs get activity logs
func GetActivityLogs(host string, verifyTLS bool, apiKey string, page int, number int) ([]models.ActivityLog, Error) {
	var params []queryParam
	if page != 0 {
		params = append(params, queryParam{Key: "page", Value: fmt.Sprint(page)})
	}
	if number != 0 {
		params = append(params, queryParam{Key: "per_page", Value: fmt.Sprint(number)})
	}

	url, err := generateURL(host, "/v3/logs", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch activity logs", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var logs []models.ActivityLog
	for _, log := range result["logs"].([]interface{}) {
		log, ok := log.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type parsing activity log, expected map[string]interface{}, got %T", log), Message: "Unable to parse API response", Code: statusCode}
		}
		parsedLog := models.ParseActivityLog(log)
		logs = append(logs, parsedLog)
	}
	return logs, Error{}
}

// GetActivityLog get specified activity log
func GetActivityLog(host string, verifyTLS bool, apiKey string, log string) (models.ActivityLog, Error) {
	params := []queryParam{{Key: "log", Value: log}}

	url, err := generateURL(host, "/v3/logs/log", params)
	if err != nil {
		return models.ActivityLog{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.ActivityLog{}, Error{Err: err, Message: "Unable to fetch activity log", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ActivityLog{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	logResult, ok := result["log"].(map[string]interface{})
	if !ok {
		return models.ActivityLog{}, Error{Err: fmt.Errorf("Unexpected type for log, expected map[string]interface{}, got %T", result["log"]), Message: "Unable to parse API response", Code: statusCode}
	}
	parsedLog := models.ParseActivityLog(logResult)
	return parsedLog, Error{}
}

// GetConfigLogs get config audit logs
func GetConfigLogs(host string, verifyTLS bool, apiKey string, project string, config string, page int, number int) ([]models.ConfigLog, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	if page != 0 {
		params = append(params, queryParam{Key: "page", Value: fmt.Sprint(page)})
	}
	if number != 0 {
		params = append(params, queryParam{Key: "per_page", Value: fmt.Sprint(number)})
	}

	url, err := generateURL(host, "/v3/configs/config/logs", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch config logs", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var logs []models.ConfigLog
	for _, log := range result["logs"].([]interface{}) {
		log, ok := log.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for ConfigLog response, expected map[string]interface{}, got %T", log), Message: "Unable to parse API response", Code: statusCode}
		}
		parsedLog := models.ParseConfigLog(log)
		logs = append(logs, parsedLog)
	}
	return logs, Error{}
}

// GetConfigLog get config audit log
func GetConfigLog(host string, verifyTLS bool, apiKey string, project string, config string, log string) (models.ConfigLog, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	params = append(params, queryParam{Key: "log", Value: log})

	url, err := generateURL(host, "/v3/configs/config/logs/log", params)
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to fetch config log", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	logResult, ok := result["log"].(map[string]interface{})
	if !ok {
		return models.ConfigLog{}, Error{Err: fmt.Errorf("Unexpected type parsing ConfigLog result, expected map[string]interface{}, got %T", result["log"]), Message: "Unable to parse API response", Code: statusCode}
	}
	parsedLog := models.ParseConfigLog(logResult)
	return parsedLog, Error{}
}

// RollbackConfigLog rollback a config log
func RollbackConfigLog(host string, verifyTLS bool, apiKey string, project string, config string, log string) (models.ConfigLog, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})
	params = append(params, queryParam{Key: "log", Value: log})

	url, err := generateURL(host, "/v3/configs/config/logs/log/rollback", params)
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to rollback config log", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigLog{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	logResult, ok := result["log"].(map[string]interface{})
	if !ok {
		return models.ConfigLog{}, Error{Err: fmt.Errorf("Unexpected type for ConfigLog response, expected map[string]interface{}, got %T", result["log"]), Message: "Unable to parse API response", Code: statusCode}
	}
	parsedLog := models.ParseConfigLog(logResult)
	return parsedLog, Error{}
}

// GetConfigServiceTokens get config service tokens
func GetConfigServiceTokens(host string, verifyTLS bool, apiKey string, project string, config string) ([]models.ConfigServiceToken, Error) {
	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/tokens", params)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to fetch service tokens", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var tokens []models.ConfigServiceToken
	for _, token := range result["tokens"].([]interface{}) {
		token, ok := token.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for ConfigServiceToken response, expected map[string]interface{}, got %T", token), Message: "Unable to parse API response", Code: statusCode}
		}
		parsedToken := models.ParseConfigServiceToken(token)
		tokens = append(tokens, parsedToken)
	}
	return tokens, Error{}
}

// CreateConfigServiceToken create a config service token
func CreateConfigServiceToken(host string, verifyTLS bool, apiKey string, project string, config string, name string, expireAt time.Time, access string) (models.ConfigServiceToken, Error) {
	postBody := map[string]interface{}{"name": name}
	if !expireAt.IsZero() {
		postBody["expire_at"] = expireAt.Unix()
	}
	postBody["access"] = access

	body, err := json.Marshal(postBody)
	if err != nil {
		return models.ConfigServiceToken{}, Error{Err: err, Message: "Invalid service token info"}
	}

	var params []queryParam
	params = append(params, queryParam{Key: "project", Value: project})
	params = append(params, queryParam{Key: "config", Value: config})

	url, err := generateURL(host, "/v3/configs/config/tokens", params)
	if err != nil {
		return models.ConfigServiceToken{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return models.ConfigServiceToken{}, Error{Err: err, Message: "Unable to create service token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return models.ConfigServiceToken{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	tokenResult, ok := result["token"].(map[string]interface{})
	if !ok {
		return models.ConfigServiceToken{}, Error{Err: fmt.Errorf("Unexpected type for token result in ConfigServiceToken, expected map[string]interface{}, got %T", result["token"]), Message: "Unable to parse API response", Code: statusCode}
	}
	info := models.ParseConfigServiceToken(tokenResult)
	return info, Error{}
}

// DeleteConfigServiceToken delete a config service token
func DeleteConfigServiceToken(host string, verifyTLS bool, apiKey string, project string, config string, slug string, token string) Error {
	postBody := map[string]interface{}{}
	if slug != "" {
		postBody["slug"] = slug
	}
	if token != "" {
		postBody["token"] = token
	}

	body, err := json.Marshal(postBody)
	if err != nil {
		return Error{Err: err, Message: "Invalid service token info"}
	}

	params := []queryParam{{Key: "project", Value: project}, {Key: "config", Value: config}}
	url, err := generateURL(host, "/v3/configs/config/tokens/token", params)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := DeleteRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return Error{Err: err, Message: "Unable to delete service token", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return Error{}
}

// ImportTemplate import projects from a template file
func ImportTemplate(host string, verifyTLS bool, apiKey string, template []byte) ([]models.ProjectInfo, Error) {
	reqBody := map[string]interface{}{}
	reqBody["template"] = string(template)
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, Error{Err: err, Message: "Invalid template"}
	}

	url, err := generateURL(host, "/v3/workplace/template/import", nil)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), body)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to import project(s)", Code: statusCode}
	}

	var result map[string]interface{}
	err = json.Unmarshal(response, &result)
	if err != nil {
		return nil, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	var info []models.ProjectInfo
	for _, project := range result["projects"].([]interface{}) {
		project, ok := project.(map[string]interface{})
		if !ok {
			return nil, Error{Err: fmt.Errorf("Unexpected type for project, expected map[string]interface{}, got %T", project), Message: "Unable to parse API response", Code: statusCode}
		}
		projectInfo := models.ParseProjectInfo(project)
		info = append(info, projectInfo)
	}
	return info, Error{}
}

func GetActorInfo(host string, verifyTLS bool, apiKey string) (models.ActorInfo, Error) {
	url, err := generateURL(host, "/v3/me", nil)
	if err != nil {
		return models.ActorInfo{}, Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, response, err := GetRequest(url, verifyTLS, apiKeyHeader(apiKey))
	if err != nil {
		return models.ActorInfo{}, Error{Err: err, Message: "Unable to fetch actor", Code: statusCode}
	}

	var info models.ActorInfo
	err = json.Unmarshal(response, &info)
	if err != nil {
		return models.ActorInfo{}, Error{Err: err, Message: "Unable to parse API response", Code: statusCode}
	}

	return info, Error{}
}

func InitiateMfaRecovery(host string, verifyTLS bool, apiKey string) Error {
	url, err := generateURL(host, "/v3/me/mfa_recovery", nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to generate url"}
	}

	statusCode, _, _, err := PostRequest(url, verifyTLS, apiKeyHeader(apiKey), nil)
	if err != nil {
		return Error{Err: err, Message: "Unable to initiate MFA recovery", Code: statusCode}
	}

	return Error{}
}
