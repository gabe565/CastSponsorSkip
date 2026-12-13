package config

import (
	"os"
	"path/filepath"
	"testing"

	"gabe565.com/castsponsorskip/internal/config/names"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadAllowChannels(t *testing.T) {
	tests := []struct {
		name string
		file string
		env  string
		args []string
		want []string
	}{
		{name: "default"},
		{name: "env", env: " Foo ,,Bar ", want: []string{"Foo", "Bar"}},
		{name: "flag", args: []string{"--" + names.FlagAllowChannels + "=Foo, Bar"}, want: []string{"Foo", "Bar"}},
		{name: "file", file: "allow-channels:\n  - Foo\n  - ' Bar '\n", want: []string{"Foo", "Bar"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfgFile := filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(cfgFile, []byte(tt.file), 0o600))
			if tt.env != "" {
				t.Setenv(EnvPrefix+"ALLOW_CHANNELS", tt.env)
			}

			cmd := &cobra.Command{}
			RegisterFlags(cmd)
			require.NoError(t, cmd.ParseFlags(append([]string{"--" + names.FlagConfig + "=" + cfgFile}, tt.args...)))

			c, err := Load(cmd)
			require.NoError(t, err)
			if tt.want == nil {
				assert.Empty(t, c.AllowChannels)
			} else {
				assert.Equal(t, tt.want, c.AllowChannels)
			}
		})
	}
}
