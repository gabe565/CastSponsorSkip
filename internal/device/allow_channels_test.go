package device

import (
	"testing"

	"gabe565.com/castsponsorskip/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestDevice_channelAllowed(t *testing.T) {
	tests := []struct {
		name    string
		allowed []string
		channel string
		want    bool
	}{
		{name: "empty allowlist", channel: "Foo", want: false},
		{name: "exact match", allowed: []string{"Foo", "Bar"}, channel: "Bar", want: true},
		{name: "case-insensitive", allowed: []string{"Foo"}, channel: "fOO", want: true},
		{name: "no match", allowed: []string{"Foo"}, channel: "Foobar", want: false},
		{name: "empty channel", allowed: []string{"Foo"}, channel: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &Device{
				config: &config.Config{AllowChannels: tt.allowed},
				meta:   VideoMeta{CurrArtist: tt.channel},
			}
			assert.Equal(t, tt.want, d.channelAllowed())
		})
	}
}
