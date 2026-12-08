/*
Copyright © 2021 Doppler <support@doppler.com>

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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"io/ioutil"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/template"
	"time"

	"github.com/DopplerHQ/cli/pkg/crypto"
	"github.com/DopplerHQ/cli/pkg/http"
	"github.com/DopplerHQ/cli/pkg/models"
	"github.com/DopplerHQ/cli/pkg/utils"
	"github.com/spf13/cobra"
	"gopkg.in/gookit/color.v1"
)

// Documentation about potentially dangerous secret names can be found here: https://docs.doppler.com/docs/accessing-secrets#injection
var dangerousSecretNames = [...]string{
	// Operating Systems environment variable names
	// Linux
	"PROMPT_COMMAND",
	"LD_PRELOAD",
	"LD_LIBRARY_PATH",
	// Windows
	"WINDIR",
	"USERPROFILE",
	// MacOS
	"DYLD_INSERT_LIBRARIES",

	// Language Interpreters environment variable names
	// Perl & Python
	"PERL5OPT",
	// Python
	"PYTHONWARNINGS",
	"BROWSER",
	// PHP
	"HOSTNAME",
	"PHPRC",
	// NodeJS
	"NODE_VERSION",
	"NODE_OPTIONS",
}

type FallbackOptions struct {
	Enable             bool
	Path               string
	LegacyPath         string
	Readonly           bool
	Exclusive          bool
	ExclusiveFlag      string
	ExitOnWriteFailure bool
	Passphrase         string
}

type MountOptions struct {
	Enable   bool
	Format   string
	Path     string
	Template string
	MaxReads int
}

func GetSecrets(config models.ScopedOptions) (map[string]models.ComputedSecret, Error) {
	utils.RequireValue("token", config.Token.Value)

	response, err := http.GetSecrets(config.APIHost.Value, utils.GetBool(config.VerifyTLS.Value, true), config.Token.Value, config.EnclaveProject.Value, config.EnclaveConfig.Value, nil, false, 0)
	if !err.IsNil() {
		return nil, Error{Err: err.Unwrap(), Message: err.Message}
	}
	secrets, parseErr := models.ParseSecrets(response)
	if parseErr != nil {
		return nil, Error{Err: parseErr, Message: "Unable to parse API response"}
	}

	return secrets, Error{}
}

func SetSecrets(config models.ScopedOptions, changeRequests []models.ChangeRequest) (map[string]models.ComputedSecret, Error) {
	utils.RequireValue("token", config.Token.Value)

	secrets, err := http.SetSecrets(config.APIHost.Value, utils.GetBool(config.VerifyTLS.Value, true), config.Token.Value, config.EnclaveProject.Value, config.EnclaveConfig.Value, nil, changeRequests)
	if !err.IsNil() {
		return nil, Error{Err: err.Unwrap(), Message: err.Message}
	}

	return secrets, Error{}
}

func GetSecretNames(config models.ScopedOptions) ([]string, Error) {
	utils.RequireValue("token", config.Token.Value)

	secretsNames, err := http.GetSecretNames(config.APIHost.Value, utils.GetBool(config.VerifyTLS.Value, true), config.Token.Value, config.EnclaveProject.Value, config.EnclaveConfig.Value, false)
	if !err.IsNil() {
		return nil, Error{Err: err.Unwrap(), Message: err.Message}
	}

	sort.Strings(secretsNames)

	return secretsNames, Error{}
}

// MountSecrets mounts
func MountSecrets(secrets []byte, mountPath string, maxReads int) (string, func(), Error) {
	if !utils.SupportsNamedPipes {
		return "", nil, Error{Err: errors.New("This OS does not support mounting a secrets file")}
	}

	if mountPath == "" {
		return "", nil, Error{Err: errors.New("Mount path cannot be blank")}
	}

	// convert mount path to absolute path
	var err error
	mountPath, err = filepath.Abs(mountPath)
	if err != nil {
		return "", nil, Error{Err: err, Message: "Unable to resolve mount path"}
	}

	if utils.Exists(mountPath) {
		return "", nil, Error{Err: errors.New("The mount path already exists. This may be due to another running instance of the Doppler CLI, or due to an improper shutdown. If this is unexpected, delete the file and try again.")}
	}

	if err := utils.CreateNamedPipe(mountPath, 0o600); err != nil {
		return "", nil, Error{Err: err, Message: "Unable to mount secrets file"}
	}

	fifoCleanupStarted := false

	// cleanup named pipe on exit
	cleanupFIFO := func() {
		fifoCleanupStarted = true

		utils.LogDebug(fmt.Sprintf("Deleting secrets mount %s", mountPath))
		if err := os.Remove(mountPath); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// ignore
				return
			}

			utils.LogDebug("Unable to delete secrets mount")
			utils.LogError(err)
		}
	}

	utils.LogDebug(fmt.Sprintf("Mounting secrets to %s", mountPath))

	// open, write, and close the named pipe, repeatedly.
	// run as goroutine to prevent blocking later operations
	go func() {
		message := "Unable to mount secrets file"
		enableReadsLimit := maxReads > 0
		numReads := 0

		for {
			if enableReadsLimit && numReads >= maxReads {
				utils.LogDebug(fmt.Sprintf("Secrets mount has reached its limit of %d read(s)", maxReads))
				break
			}

			// this operation blocks until the FIFO is opened for reads
			f, err := os.OpenFile(mountPath, os.O_WRONLY, os.ModeNamedPipe) // #nosec G304
			if err != nil {
				// race: cleanup has already begun; no need to error
				if errors.Is(err, fs.ErrNotExist) && fifoCleanupStarted {
					break
				}
				cleanupFIFO()
				utils.HandleError(err, message)
			}

			if enableReadsLimit {
				numReads++
			}
			utils.LogDebug("Secrets mount opened by reader")

			if _, err := f.Write(secrets); err != nil {
				// race: cleanup has already begun; no need to error
				if errors.Is(err, fs.ErrNotExist) && fifoCleanupStarted {
					break
				}
				// broken pipe occurs when reader closes pipe before writing completes (eg. with vite dev server)
				if errors.Is(err, syscall.EPIPE) {
					utils.LogDebug("Reader closed pipe before write completed")
					_ = f.Close()
					continue
				}

				cleanupFIFO()
				utils.HandleError(err, message)
			}

			if err := f.Close(); err != nil {
				// race: cleanup has already begun; no need to error
				if errors.Is(err, fs.ErrNotExist) && fifoCleanupStarted {
					break
				}
				// broken pipe on close is safe to ignore - the reader has already disconnected
				if errors.Is(err, syscall.EPIPE) {
					utils.LogDebug("Pipe closed by reader")
					continue
				}

				cleanupFIFO()
				utils.HandleError(err, message)
			}

			// delay before re-opening file so reader can detect an EOF.
			// if we immediately re-open the file, the original reader will keep reading
			time.Sleep(time.Millisecond * 10)
		}

		cleanupFIFO()
	}()

	return mountPath, cleanupFIFO, Error{}
}

func ReadTemplateFile(filePath string) string {
	templateFilePath, err := utils.GetFilePath(filePath)
	if err != nil {
		utils.HandleError(err, "Unable to parse template file path")
	}

	var templateFile []byte
	templateFile, err = ioutil.ReadFile(templateFilePath) // #nosec G304
	if err != nil {
		utils.HandleError(err, "Unable to read template file")
	}
	return string(templateFile)
}

func RenderSecretsTemplate(templateBody string, secretsMap map[string]string) string {
	funcs := map[string]interface{}{
		"tojson": func(value interface{}) (string, error) {
			body, err := json.Marshal(value)
			if err != nil {
				return "", err
			}
			return string(body), nil
		},
		"fromjson": func(value string) (interface{}, error) {
			var result interface{}
			err := json.Unmarshal([]byte(value), &result)
			if err != nil {
				return "", err
			}
			return result, nil
		},
	}
	template, err := template.New("Secrets").Funcs(funcs).Parse(templateBody)
	if err != nil {
		utils.HandleError(err, "Unable to parse template text")
	}

	buffer := new(strings.Builder)
	err = template.Execute(buffer, secretsMap)
	if err != nil {
		utils.HandleError(err, "Unable to render template")
	}

	return buffer.String()
}

func MissingSecrets(secrets map[string]string, secretsToInclude []string) []string {
	var missingSecrets []string
	for _, name := range secretsToInclude {
		if _, ok := secrets[name]; !ok {
			missingSecrets = append(missingSecrets, name)
		}
	}

	return missingSecrets
}

// CheckForDangerousSecretNames checks for potential dangerous secret names.
// Documentation about potentially dangerous secret names can be found here: https://docs.doppler.com/docs/accessing-secrets#injection
func CheckForDangerousSecretNames(secrets map[string]string) error {
	dangerousSecretNamesFound := []string{}

	for _, dangerousName := range dangerousSecretNames {
		if _, ok := secrets[dangerousName]; ok {
			dangerousSecretNamesFound = append(dangerousSecretNamesFound, dangerousName)
		}
	}

	if len(dangerousSecretNamesFound) > 0 {
		return fmt.Errorf("your config contains the following potentially dangerous secret names (https://docs.doppler.com/docs/accessing-secrets#injection):\n- %s", strings.Join(dangerousSecretNamesFound, "\n- "))
	}

	return nil
}

func ValidateSecrets(secrets map[string]string, secretsToInclude []string, exitOnMissingIncludedSecrets bool, mountOptions MountOptions) {
	if len(secretsToInclude) > 0 {
		missingSecrets := MissingSecrets(secrets, secretsToInclude)
		if len(missingSecrets) > 0 {
			err := fmt.Errorf("the following secrets you are trying to include do not exist in your config:\n- %v", strings.Join(missingSecrets, "\n- "))
			if exitOnMissingIncludedSecrets {
				utils.HandleError(err)
			} else {
				utils.LogWarning(err.Error())
			}
		}
	}

	// The potentially dangerous secret names only are only dangerous when they are set
	// as environment variables since they have the potential to change the default shell behavior.
	// When mounting the secrets into a file these are not dangerous
	if !mountOptions.Enable {
		if err := CheckForDangerousSecretNames(secrets); err != nil {
			utils.LogWarning(err.Error())
		}
	}
}

func PrepareSecrets(dopplerSecrets map[string]string, secretsBytes []byte, originalEnv []string, preserveEnv string, mountOptions MountOptions) ([]string, func()) {
	env := []string{}
	secrets := map[string]string{}
	var onExit func()
	if mountOptions.Enable {
		secrets = dopplerSecrets
		env = originalEnv

		// For template format, render the template using the parsed secrets
		if mountOptions.Format == models.TemplateMountFormat {
			secretsBytes = []byte(RenderSecretsTemplate(mountOptions.Template, secrets))
		}
		absMountPath, handler, err := MountSecrets(secretsBytes, mountOptions.Path, mountOptions.MaxReads)
		if !err.IsNil() {
			utils.HandleError(err.Unwrap(), err.Message)
		}
		mountPath := absMountPath
		onExit = handler

		// export path to mounted file
		env = append(env, fmt.Sprintf("%s=%s", "DOPPLER_CLI_SECRETS_PATH", mountPath))
	} else {
		// remove any reserved keys from secrets
		reservedKeys := []string{"PATH", "PS1", "HOME"}
		for _, reservedKey := range reservedKeys {
			if _, found := dopplerSecrets[reservedKey]; found {
				utils.LogDebug(fmt.Sprintf("Ignoring reserved secret %s", reservedKey))
				delete(dopplerSecrets, reservedKey)
			}
		}

		existingEnvKeys := utils.ParseEnvStrings(originalEnv)

		if preserveEnv != "false" {
			secretsToPreserve := strings.Split(preserveEnv, ",")

			// use doppler secrets
			for name, value := range dopplerSecrets {
				secrets[name] = value
			}
			// then use existing env vars
			for name, value := range existingEnvKeys {
				_, isDopplerSecret := secrets[name]
				preserveEnvVar := preserveEnv == "true" || utils.Contains(secretsToPreserve, name)
				if isDopplerSecret && !preserveEnvVar {
					continue
				}

				if isDopplerSecret {
					utils.LogDebug(fmt.Sprintf("Ignoring Doppler secret %s", name))
				}
				secrets[name] = value
			}
		} else {
			// use existing env vars
			for name, value := range existingEnvKeys {
				secrets[name] = value
			}
			// then use doppler secrets
			for name, value := range dopplerSecrets {
				secrets[name] = value
			}
		}

		for _, envVar := range utils.MapToEnvFormat(secrets, false) {
			env = append(env, envVar)
		}
	}

	return env, onExit
}

// FetchSecrets from Doppler and handle fallback file.
// It returns a tuple of the raw response bytes and a boolean of whether the result was from a cache/fallback file.
// The caller is responsible for parsing the bytes if needed (e.g., JSON to map for env injection).
// allowPollHold is false when the secrets are known to have changed, so that a hold from the poll service can't keep the old ones.
func FetchSecrets(localConfig models.ScopedOptions, enableCache bool, fallbackOpts FallbackOptions, metadataPath string, nameTransformer *models.SecretsNameTransformer, dynamicSecretsTTL time.Duration, format models.SecretsFormat, secretNames []string, allowPollHold bool) ([]byte, bool) {
	if fallbackOpts.Exclusive {
		if !fallbackOpts.Enable {
			utils.HandleError(errors.New("Conflict: unable to specify --no-fallback with " + fallbackOpts.ExclusiveFlag))
		}
		return readFallbackFile(fallbackOpts.Path, fallbackOpts.LegacyPath, fallbackOpts.Passphrase, false), true
	}

	// this scenario likely isn't possible, but just to be safe, disable using cache when there's no metadata file
	enableCache = enableCache && metadataPath != ""
	writeFallbackFile := fallbackOpts.Enable && !fallbackOpts.Readonly && nameTransformer == nil

	// poll for changes to the cached secrets, and download using v4 when they have changed or aren't cached.
	// any failure leaves the fetch to v3, and isn't remembered, so the next fetch tries v4 again. the poll service
	// can instead ask for a hold, which is remembered, so that an outage of it doesn't send every client to v3 at once
	var pollable models.SecretsFileMetadata
	var cachedSecrets []byte
	if enableCache {
		requestIdentity := secretsRequestIdentity(localConfig, format, nameTransformer, dynamicSecretsTTL, secretNames)
		pollable, cachedSecrets = pollableSecretsCache(metadataPath, fallbackOpts, requestIdentity)

		// with no cached secrets to poll for, download as if they had changed
		poll := http.PollChanged
		if pollable.PollETag != "" {
			if allowPollHold && writeFallbackFile && pollHoldAhead(pollable.PollHoldUntil, timeNow()) {
				utils.LogDebug("Holding cached secrets from fallback file until the next poll")
				return cachedSecrets, true
			}

			var retryAfter time.Duration
			var httpErr http.Error
			poll, retryAfter, httpErr = http.PollSecretsChange(localConfig.APIHost.Value, utils.GetBool(localConfig.VerifyTLS.Value, true), pollable.PollETag)
			if poll == http.PollUnavailable {
				utils.LogDebug("Unable to poll for secrets changes, using v3")
				utils.LogDebugError(httpErr.Unwrap())
			}
			// a hold is remembered in the metadata file, so a read-only fallback can't hold, as its hold could never end
			if poll == http.PollHold && allowPollHold && writeFallbackFile && holdSecrets(metadataPath, pollable, retryAfter) {
				return cachedSecrets, true
			}
			// any other answer ends the streak of holds, whatever the download that follows does
			if poll != http.PollHold && writeFallbackFile && (pollable.PollHoldLimit != 0 || pollable.PollHoldUntil != 0) {
				writePollHold(metadataPath, pollable, 0, 0)
			}
		}
		if poll == http.PollCurrent {
			utils.LogDebug("Using cached secrets from fallback file")
			return cachedSecrets, true
		}
		// without a fallback file to store the poll etag with, every fetch would be a full v4 download
		if poll == http.PollChanged && writeFallbackFile {
			if response, ok := downloadSecretsV4(localConfig, fallbackOpts, metadataPath, requestIdentity, nameTransformer, dynamicSecretsTTL, format, secretNames); ok {
				return response, false
			}
		}
	}

	// a pollable cache has been read already, along with the v3 etag that was stored with it
	etag := pollable.ETag
	if enableCache && pollable.PollETag == "" {
		etag = getCacheFileETag(metadataPath, fallbackOpts.Path)
	}

	statusCode, respHeaders, response, httpErr := http.DownloadSecrets(localConfig.APIHost.Value, utils.GetBool(localConfig.VerifyTLS.Value, true), localConfig.Token.Value, localConfig.EnclaveProject.Value, localConfig.EnclaveConfig.Value, format, nameTransformer, etag, dynamicSecretsTTL, secretNames)
	if !httpErr.IsNil() {
		canUseFallback := statusCode != 401 && statusCode != 403 && statusCode != 404
		if !canUseFallback {
			utils.LogDebug(fmt.Sprintf("Received %v. Deleting (if exists) %v", statusCode, fallbackOpts.Path))
			_ = os.Remove(fallbackOpts.Path)
			utils.LogDebug(fmt.Sprintf("Received %v. Deleting (if exists) %v", statusCode, fallbackOpts.LegacyPath))
			_ = os.Remove(fallbackOpts.LegacyPath)
			utils.LogDebug(fmt.Sprintf("Received %v. Deleting (if exists) %v", statusCode, metadataPath))
			_ = os.Remove(metadataPath)
		}

		if fallbackOpts.Enable && canUseFallback {
			utils.Log("Unable to fetch secrets from the Doppler API")
			utils.LogError(httpErr.Unwrap())
			return readFallbackFile(fallbackOpts.Path, fallbackOpts.LegacyPath, fallbackOpts.Passphrase, false), true
		}
		utils.HandleError(httpErr.Unwrap(), httpErr.Message)
	}

	if enableCache && statusCode == 304 {
		utils.LogDebug("Using cached secrets from fallback file")
		if pollable.PollETag != "" {
			return cachedSecrets, true
		}

		cache, err := SecretsCacheFileBytes(fallbackOpts.Path, fallbackOpts.Passphrase)
		if !err.IsNil() {
			utils.LogDebugError(err.Unwrap())
			utils.LogDebug(err.Message)

			// we have to exit here as we don't have any secrets
			utils.HandleError(err.Unwrap(), err.Message)
		}

		return cache, true
	}

	if writeFallbackFile {
		encryptedResponse := encryptToFallbackFile(fallbackOpts, response)

		if enableCache {
			if etag := respHeaders.Get("etag"); etag != "" {
				metadata := models.SecretsFileMetadata{ETag: etag, Hash: crypto.Hash(encryptedResponse)}
				// when v3 returned the secrets that the poll etag is for, it can still tell whether they've changed
				if bytes.Equal(response, cachedSecrets) {
					metadata.PollETag = pollable.PollETag
					metadata.RequestIdentity = pollable.RequestIdentity
				}

				if err := WriteMetadataFile(metadataPath, metadata); !err.IsNil() {
					utils.LogDebugError(err.Unwrap())
					utils.LogDebug(err.Message)
				}
			} else {
				utils.LogDebug("API response does not contain ETag")
			}
		}
	}

	return response, false
}

// downloadSecretsV4 downloads the secrets using v4 and writes them to the fallback file, along with the poll etag
// that lets the next fetch poll. It returns false when the secrets must be downloaded using v3 instead.
func downloadSecretsV4(localConfig models.ScopedOptions, fallbackOpts FallbackOptions, metadataPath string, requestIdentity string, nameTransformer *models.SecretsNameTransformer, dynamicSecretsTTL time.Duration, format models.SecretsFormat, secretNames []string) ([]byte, bool) {
	response, pollETag, httpErr := http.DownloadSecretsV4(localConfig.APIHost.Value, utils.GetBool(localConfig.VerifyTLS.Value, true), localConfig.Token.Value, localConfig.EnclaveProject.Value, localConfig.EnclaveConfig.Value, format, nameTransformer, dynamicSecretsTTL, secretNames)
	if !httpErr.IsNil() {
		utils.LogDebug("Unable to download secrets using v4, using v3")
		utils.LogDebugError(httpErr.Unwrap())
		return nil, false
	}

	encryptedResponse := encryptToFallbackFile(fallbackOpts, response)
	if pollETag == "" {
		utils.LogDebug("API response does not contain poll ETag")
		return response, true
	}

	metadata := models.SecretsFileMetadata{Hash: crypto.Hash(encryptedResponse), PollETag: pollETag, RequestIdentity: requestIdentity}
	if err := WriteMetadataFile(metadataPath, metadata); !err.IsNil() {
		utils.LogDebugError(err.Unwrap())
		utils.LogDebug(err.Message)
	}

	return response, true
}

// timeNow is replaced by tests
var timeNow = time.Now

// pollHoldJitter spreads out the ends of the streaks of holds that began together, so the clients don't all return to v3 at once
const pollHoldJitter = 5 * time.Minute

// pollHoldAhead returns whether a saved time is still to come. one further ahead than a streak of holds can last is
// from a clock that went back, and isn't honored
func pollHoldAhead(unix int64, now time.Time) bool {
	at := time.Unix(unix, 0)
	return now.Before(at) && at.Sub(now) <= http.MaxPollHold+pollHoldJitter
}

// holdSecrets records a hold, and returns whether the cached secrets can be held. a hold that arrives once the streak
// has reached its limit ends the streak, so the secrets are downloaded using v3, and the next hold begins a new streak
func holdSecrets(metadataPath string, metadata models.SecretsFileMetadata, retryAfter time.Duration) bool {
	// timed from the answer, as a slow poll would otherwise shorten the hold
	now := timeNow()
	limit := time.Unix(metadata.PollHoldLimit, 0)
	if metadata.PollHoldLimit == 0 || limit.Sub(now) > http.MaxPollHold+pollHoldJitter {
		jitter := time.Duration(rand.Int64N(int64(2*pollHoldJitter)+1)) - pollHoldJitter // #nosec G404
		limit = now.Add(http.MaxPollHold + jitter)
	}

	if !now.Before(limit) {
		utils.LogDebug("Cached secrets have been held for too long, using v3")
		writePollHold(metadataPath, metadata, 0, 0)
		return false
	}

	// rounded up, so the hold doesn't end early
	holdUntil := now.Add(retryAfter + time.Second - 1).Unix()
	// a hold that isn't saved could never end, as its streak would begin again on every fetch
	if !writePollHold(metadataPath, metadata, limit.Unix(), min(holdUntil, limit.Unix())) {
		utils.LogDebug("Unable to save the hold, using v3")
		return false
	}
	utils.LogDebug(fmt.Sprintf("Poll service asked to hold for %s, using cached secrets from fallback file", retryAfter))
	return true
}

// writePollHold writes the metadata file with the specified streak of holds, which zero clears, and returns whether it was written
func writePollHold(metadataPath string, metadata models.SecretsFileMetadata, holdLimit int64, holdUntil int64) bool {
	metadata.PollHoldLimit, metadata.PollHoldUntil = holdLimit, holdUntil
	if err := WriteMetadataFile(metadataPath, metadata); !err.IsNil() {
		utils.LogDebugError(err.Unwrap())
		utils.LogDebug(err.Message)
		return false
	}
	return true
}

// secretsRequestIdentity identifies what a secrets download asks for, as the secrets cached for one request can't answer another
func secretsRequestIdentity(localConfig models.ScopedOptions, format models.SecretsFormat, nameTransformer *models.SecretsNameTransformer, dynamicSecretsTTL time.Duration, secretNames []string) string {
	project := localConfig.EnclaveProject.Value
	config := localConfig.EnclaveConfig.Value
	verifyTLS := strconv.FormatBool(utils.GetBool(localConfig.VerifyTLS.Value, true))
	// the fallback file hash leaves out the project and config unless both are set
	parts := []string{GenerateFallbackFileHash(localConfig.Token.Value, project, config, format, nameTransformer, secretNames), project, config, dynamicSecretsTTL.String(), verifyTLS, localConfig.APIHost.Value}
	return crypto.Hash(strings.Join(parts, ":"))
}

// pollableSecretsCache returns the metadata of the fallback file, which has the poll etag, along with the secrets in it.
// A poll can only stand in for a download whose secrets we still have, so both are empty unless the fallback file
// holds what this same request last downloaded, and it decrypts.
func pollableSecretsCache(metadataPath string, fallbackOpts FallbackOptions, requestIdentity string) (models.SecretsFileMetadata, []byte) {
	metadata, Err := MetadataFile(metadataPath)
	if !Err.IsNil() || metadata.PollETag == "" || metadata.RequestIdentity != requestIdentity {
		return models.SecretsFileMetadata{}, nil
	}

	cacheFileBytes, err := ioutil.ReadFile(fallbackOpts.Path) // #nosec G304
	if err != nil || crypto.Hash(string(cacheFileBytes)) != metadata.Hash {
		return models.SecretsFileMetadata{}, nil
	}

	cache, err := crypto.Decrypt(fallbackOpts.Passphrase, cacheFileBytes)
	if err != nil {
		return models.SecretsFileMetadata{}, nil
	}

	return metadata, []byte(cache)
}

// encryptToFallbackFile writes the secrets to the fallback file, and returns the file's contents
func encryptToFallbackFile(fallbackOpts FallbackOptions, response []byte) string {
	utils.LogDebug("Encrypting secrets")
	encryptedResponse, err := crypto.Encrypt(fallbackOpts.Passphrase, response, "base64")
	if err != nil {
		utils.HandleError(err, "Unable to encrypt your secrets. No fallback file has been written.")
	}

	utils.LogDebug(fmt.Sprintf("Writing to fallback file %s", fallbackOpts.Path))
	if err := utils.WriteFile(fallbackOpts.Path, []byte(encryptedResponse), utils.RestrictedFilePerms()); err != nil {
		utils.Log("Unable to write to fallback file")
		if fallbackOpts.ExitOnWriteFailure {
			utils.HandleError(err, "", strings.Join(WriteFailureMessage(), "\n"))
		} else {
			utils.LogDebugError(err)
		}
	}

	return encryptedResponse
}

func Run(cmd *cobra.Command, args []string, env []string, forwardSignals bool) (*exec.Cmd, error) {
	var c *exec.Cmd
	var err error

	if cmd.Flags().Changed("command") {
		command := cmd.Flag("command").Value.String()
		c, err = utils.RunCommandString(command, env, os.Stdin, os.Stdout, os.Stderr, forwardSignals)
	} else {
		c, err = utils.RunCommand(args, env, os.Stdin, os.Stdout, os.Stderr, forwardSignals)
	}

	return c, err
}

func readFallbackFile(path string, legacyPath string, passphrase string, silent bool) []byte {
	// avoid re-logging if re-running for legacy file
	// TODO remove this when removing legacy path support
	if !silent {
		utils.Log("Reading secrets from fallback file")
	}
	utils.LogDebug(fmt.Sprintf("Using fallback file %s", path))

	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			// attempt to read from the legacy path, in case the fallback file was created with an older version of the CLI
			// TODO remove this when releasing CLI v4 (DPLR-435)
			if legacyPath != "" {
				return readFallbackFile(legacyPath, "", passphrase, true)
			}

			utils.HandleError(errors.New("The fallback file does not exist"))
		}

		utils.HandleError(err, "Unable to read fallback file")
	}

	response, err := ioutil.ReadFile(path) // #nosec G304
	if err != nil {
		utils.HandleError(err, "Unable to read fallback file")
	}

	utils.LogDebug("Decrypting fallback file")
	decryptedSecrets, err := crypto.Decrypt(passphrase, response)
	if err != nil {
		var msg []string
		msg = append(msg, "")
		msg = append(msg, "=== More Info ===")
		msg = append(msg, "")
		msg = append(msg, color.Green.Render("Why did decryption fail?"))
		msg = append(msg, "The most common cause of decryption failure is using an incorrect passphrase.")
		msg = append(msg, "The default passphrase is computed using your token, project, and config.")
		msg = append(msg, "You must use the same token, project, and config that you used when saving the backup file.")
		msg = append(msg, "")
		msg = append(msg, color.Green.Render("What should I do now?"))
		msg = append(msg, "Ensure you are using the same scope that you used when creating the fallback file.")
		msg = append(msg, "Alternatively, manually specify your configuration using the appropriate flags (e.g. --project).")
		msg = append(msg, "")
		msg = append(msg, "Run 'doppler run --help' for more info.")
		msg = append(msg, "")

		utils.HandleError(err, "Unable to decrypt fallback file", strings.Join(msg, "\n"))
	}

	return []byte(decryptedSecrets)
}

func WriteFailureMessage() []string {
	var msg []string

	msg = append(msg, "")
	msg = append(msg, "=== More Info ===")
	msg = append(msg, "")
	msg = append(msg, color.Green.Render("Why did doppler exit?"))
	msg = append(msg, "Doppler failed to make a local backup of your secrets, known as a fallback file.")
	msg = append(msg, "The most common cause for this is insufficient permissions, including trying to use a fallback file created by a different user.")
	msg = append(msg, "")
	msg = append(msg, color.Green.Render("Why does this matter?"))
	msg = append(msg, "Without the fallback file, your secrets would be inaccessible in the event of a network outage or Doppler downtime.")
	msg = append(msg, "This could mean your development is blocked, or it could mean that your production services can't start up.")
	msg = append(msg, "")
	msg = append(msg, color.Green.Render("What should I do now?"))
	msg = append(msg, "1. You can change the location of the fallback file using the '--fallback' flag.")
	msg = append(msg, "2. You can attempt to debug and fix the local error causing the write failure.")
	msg = append(msg, "3. You can choose to ignore this error using the '--no-exit-on-write-failure' flag, but be forewarned that this is probably a really bad idea.")
	msg = append(msg, "")
	msg = append(msg, "Run 'doppler run --help' for more info.")
	msg = append(msg, "")

	return msg
}

// ParseSecrets parses JSON-formatted secrets bytes into a map
func ParseSecrets(response []byte) (map[string]string, error) {
	secrets := map[string]string{}
	err := json.Unmarshal(response, &secrets)
	return secrets, err
}

func getCacheFileETag(metadataPath string, cachePath string) string {
	metadata, Err := MetadataFile(metadataPath)
	if !Err.IsNil() {
		utils.LogDebugError(Err.Unwrap())
		utils.LogDebug(Err.Message)
		return ""
	}

	if metadata.Hash == "" {
		return metadata.ETag
	}

	// verify hash
	cacheFileBytes, err := ioutil.ReadFile(cachePath) // #nosec G304
	if err == nil {
		cacheFileContents := string(cacheFileBytes)
		hash := crypto.Hash(cacheFileContents)

		if hash == metadata.Hash {
			return metadata.ETag
		}

		utils.LogDebug("Fallback file failed hash check, ignoring cached secrets")
	}

	return ""
}
