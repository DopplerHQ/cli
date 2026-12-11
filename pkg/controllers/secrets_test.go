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

package controllers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DopplerHQ/cli/pkg/models"
	"github.com/DopplerHQ/cli/pkg/utils"
	"github.com/stretchr/testify/assert"
)

type dangerousSecretNameTestCase struct {
	name                         string
	secrets                      map[string]string
	expectedDangerousSecretNames []string
}

func TestCheckForDangerousSecretNames(t *testing.T) {
	testCases := []dangerousSecretNameTestCase{
		{
			name: "Should not find any dangerous secret names",
			secrets: map[string]string{
				"MY_SECRET": "123",
			},
			expectedDangerousSecretNames: nil,
		},
		{
			name: "Should find a dangerous secret name",
			secrets: map[string]string{
				"DYLD_INSERT_LIBRARIES": "123",
				"MY_SECRET":             "123",
			},
			expectedDangerousSecretNames: []string{"DYLD_INSERT_LIBRARIES"},
		},
		{
			name: "Should find multiple dangerous secret names",
			secrets: map[string]string{
				"DYLD_INSERT_LIBRARIES": "123",
				"MY_SECRET":             "123",
				"LD_LIBRARY_PATH":       "123",
				"WINDIR":                "123",
				"PROMPT_COMMAND":        "123",
			},
			expectedDangerousSecretNames: []string{"DYLD_INSERT_LIBRARIES", "LD_LIBRARY_PATH", "WINDIR", "PROMPT_COMMAND"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CheckForDangerousSecretNames(testCase.secrets)
			if testCase.expectedDangerousSecretNames == nil {
				assert.Nil(t, nil, err)
			} else {
				for _, v := range testCase.expectedDangerousSecretNames {
					assert.Contains(t, err.Error(), v)
				}
			}
		})
	}
}

func TestMountSecrets(t *testing.T) {
	if !utils.SupportsNamedPipes {
		t.Skip("Named pipes not supported on this platform")
	}

	secrets := []byte(`{"SECRET_KEY":"secret_value"}`)
	mountPath := filepath.Join(t.TempDir(), "secrets_mount")

	path, cleanup, err := MountSecrets(secrets, mountPath, 1)
	if !err.IsNil() {
		t.Fatalf("MountSecrets failed: %v", err.Err)
	}
	defer cleanup()

	time.Sleep(50 * time.Millisecond)

	content, readErr := os.ReadFile(path)
	assert.NoError(t, readErr)
	assert.Equal(t, string(secrets), string(content))
}

func TestMountSecretsBrokenPipe(t *testing.T) {
	if !utils.SupportsNamedPipes {
		t.Skip("Named pipes not supported on this platform")
	}

	// large data to exceed pipe buffer and trigger EPIPE when reader closes early
	secrets := make([]byte, 256*1024)
	for i := range secrets {
		secrets[i] = byte('A' + (i % 26))
	}
	mountPath := filepath.Join(t.TempDir(), "secrets_mount_epipe")

	path, cleanup, err := MountSecrets(secrets, mountPath, 11)
	if !err.IsNil() {
		t.Fatalf("MountSecrets failed: %v", err.Err)
	}
	defer cleanup()

	time.Sleep(50 * time.Millisecond)

	for i := 0; i < 10; i++ {
		f, openErr := os.OpenFile(path, os.O_RDONLY, 0)
		if openErr != nil {
			continue
		}
		f.Read(make([]byte, 1))
		f.Close()
		time.Sleep(5 * time.Millisecond)
	}

	content, readErr := os.ReadFile(path)
	assert.NoError(t, readErr, "mount should survive broken pipe")
	assert.Equal(t, secrets, content)
}

func TestPrepareSecretsMountsRawBytes(t *testing.T) {
	if !utils.SupportsNamedPipes {
		t.Skip("Named pipes not supported on this platform")
	}

	// Raw bytes from the backend (simulating what FetchSecrets returns)
	// This tests that PrepareSecrets uses the raw bytes directly for mounting
	secretsBytes := []byte("SECRET=value\\nwith_escaped_newline")

	mountPath := filepath.Join(t.TempDir(), "formatted_secrets")
	mountOptions := MountOptions{
		Enable:   true,
		Format:   "docker",
		Path:     mountPath,
		MaxReads: 1,
	}

	// Pass empty secrets map and raw bytes for mounting
	env, cleanup := PrepareSecrets(map[string]string{}, secretsBytes, []string{}, "false", mountOptions)
	if cleanup != nil {
		defer cleanup()
	}

	// Verify DOPPLER_CLI_SECRETS_PATH is set
	var secretsPath string
	for _, e := range env {
		if strings.HasPrefix(e, "DOPPLER_CLI_SECRETS_PATH=") {
			secretsPath = strings.TrimPrefix(e, "DOPPLER_CLI_SECRETS_PATH=")
			break
		}
	}
	assert.NotEmpty(t, secretsPath, "DOPPLER_CLI_SECRETS_PATH should be set")

	time.Sleep(50 * time.Millisecond)

	// Read the mounted file and verify it contains the raw bytes
	content, readErr := os.ReadFile(secretsPath)
	assert.NoError(t, readErr)
	assert.Equal(t, secretsBytes, content, "mounted file should contain raw bytes from backend")
}

func TestMissingSecretsWithNameTransformer(t *testing.T) {
	testCases := []struct {
		name            string
		secrets         map[string]string
		include         []string
		nameTransformer *models.SecretsNameTransformer
		expectedMissing []string
	}{
		{
			name:            "nil transformer matches untransformed names",
			secrets:         map[string]string{"SOME_SECRET": "value"},
			include:         []string{"SOME_SECRET", "OTHER_SECRET"},
			nameTransformer: nil,
			expectedMissing: []string{"OTHER_SECRET"},
		},
		{
			name:            "tf-var transformer",
			secrets:         map[string]string{"TF_VAR_some_secret": "value"},
			include:         []string{"SOME_SECRET"},
			nameTransformer: models.TFVarTransformer,
			expectedMissing: nil,
		},
		{
			name:            "upper-camel transformer",
			secrets:         map[string]string{"SomeSecret": "value"},
			include:         []string{"SOME_SECRET"},
			nameTransformer: models.UpperCamelTransformer,
			expectedMissing: nil,
		},
		{
			name:            "camel transformer",
			secrets:         map[string]string{"someSecret": "value"},
			include:         []string{"SOME_SECRET"},
			nameTransformer: models.CamelTransformer,
			expectedMissing: nil,
		},
		{
			name:            "lower-kebab transformer",
			secrets:         map[string]string{"some-secret": "value"},
			include:         []string{"SOME_SECRET"},
			nameTransformer: models.LowerKebabTransformer,
			expectedMissing: nil,
		},
		{
			name:            "lower-snake transformer",
			secrets:         map[string]string{"some_secret": "value"},
			include:         []string{"SOME_SECRET"},
			nameTransformer: models.LowerSnakeTransformer,
			expectedMissing: nil,
		},
		{
			name:            "dotnet transformer",
			secrets:         map[string]string{"Some:SecretName": "value"},
			include:         []string{"SOME__SECRET_NAME"},
			nameTransformer: models.DotNETTransformer,
			expectedMissing: nil,
		},
		{
			name:            "dotnet-env transformer",
			secrets:         map[string]string{"Some__SecretName": "value"},
			include:         []string{"SOME__SECRET_NAME"},
			nameTransformer: models.DotNETEnvTransformer,
			expectedMissing: nil,
		},
		{
			name:            "reports original secret name when missing with transformer",
			secrets:         map[string]string{"TF_VAR_some_secret": "value"},
			include:         []string{"SOME_SECRET", "MISSING_SECRET"},
			nameTransformer: models.TFVarTransformer,
			expectedMissing: []string{"MISSING_SECRET"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			missing := MissingSecrets(tc.secrets, tc.include, tc.nameTransformer)
			assert.Equal(t, tc.expectedMissing, missing)
		})
	}
}
