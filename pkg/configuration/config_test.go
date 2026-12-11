/*
Copyright © 2022 Doppler <support@doppler.com>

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
package configuration

import (
	"testing"

	"github.com/DopplerHQ/cli/pkg/models"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

func newTestCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().String("token", "", "")
	cmd.Flags().String("api-host", "https://api.doppler.com", "")
	cmd.Flags().String("dashboard-host", "https://dashboard.doppler.com", "")
	cmd.Flags().Bool("no-verify-tls", false, "")
	cmd.Flags().String("project", "", "")
	cmd.Flags().String("config", "", "")
	return cmd
}

func withTestConfig(t *testing.T, scoped map[string]models.FileScopedOptions) {
	t.Helper()
	origContents := configContents
	origScope := Scope
	origCanReadEnv := CanReadEnv
	t.Cleanup(func() {
		configContents = origContents
		Scope = origScope
		CanReadEnv = origCanReadEnv
	})

	Scope = "/"
	CanReadEnv = true
	configContents = models.ConfigFile{Scoped: scoped}
}

func TestLocalConfigWithStaleKeyringAndEnvToken(t *testing.T) {
	keyring.MockInit()
	withTestConfig(t, map[string]models.FileScopedOptions{
		"/": {Token: GenerateKeyringID("deleted-keyring-entry")},
	})

	t.Setenv("DOPPLER_TOKEN", "dp.st.prd.envtoken")
	cmd := newTestCommand()

	cfg := LocalConfig(cmd)
	assert.Equal(t, "dp.st.prd.envtoken", cfg.Token.Value)
	assert.Equal(t, models.EnvironmentSource.String(), cfg.Token.Source)
}

func TestLocalConfigWithStaleKeyringAndFlagToken(t *testing.T) {
	keyring.MockInit()
	withTestConfig(t, map[string]models.FileScopedOptions{
		"/": {Token: GenerateKeyringID("deleted-keyring-entry")},
	})

	cmd := newTestCommand()
	require.NoError(t, cmd.Flags().Set("token", "dp.st.prd.flagtoken"))

	cfg := LocalConfig(cmd)
	assert.Equal(t, "dp.st.prd.flagtoken", cfg.Token.Value)
	assert.Equal(t, models.FlagSource.String(), cfg.Token.Source)
}

func TestLocalConfigResolvesValidKeyringToken(t *testing.T) {
	keyring.MockInit()
	keyringID := GenerateKeyringID("valid-entry")
	setErr := SetKeyring(keyringID, "dp.pt.storedtoken")
	require.True(t, setErr.IsNil())

	withTestConfig(t, map[string]models.FileScopedOptions{
		"/": {Token: keyringID},
	})

	t.Setenv("DOPPLER_TOKEN", "")
	cmd := newTestCommand()

	cfg := LocalConfig(cmd)
	assert.Equal(t, "dp.pt.storedtoken", cfg.Token.Value)
	assert.Equal(t, models.ConfigFileSource.String(), cfg.Token.Source)
}

func TestWithoutKeyringHelpersSkipMissingKeyringEntry(t *testing.T) {
	keyring.MockInit()
	keyringID := GenerateKeyringID("deleted-keyring-entry")
	withTestConfig(t, map[string]models.FileScopedOptions{
		"/": {
			Token:   keyringID,
			APIHost: "https://api.example.com",
		},
	})

	t.Setenv("DOPPLER_TOKEN", "")
	cmd := newTestCommand()

	scoped := GetWithoutKeyring("/")
	assert.Equal(t, keyringID, scoped.Token.Value)
	assert.Equal(t, "https://api.example.com", scoped.APIHost.Value)

	local := LocalConfigWithoutKeyring(cmd)
	assert.Equal(t, keyringID, local.Token.Value)
	assert.Equal(t, "https://api.example.com", local.APIHost.Value)
}

func TestGetKeyringNotFoundMessageIsActionable(t *testing.T) {
	keyring.MockInit()

	_, err := GetKeyring(GenerateKeyringID("missing-entry"))
	assert.False(t, err.IsNil())
	assert.Equal(t, keyring.ErrNotFound, err.Unwrap())
	assert.Contains(t, err.Message, "doppler login")
	assert.Contains(t, err.Message, "doppler configure unset token")
}
