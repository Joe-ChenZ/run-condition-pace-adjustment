package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadConfig(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    config
		wantErr bool
	}{
		{
			name:    "one location",
			content: `{"locations": [{"name": "houston", "lat": 29.76, "lon": -95.37}]}`,
			want:    config{Locations: []Location{{Name: "houston", Lat: 29.76, Lon: -95.37}}},
		},
		{name: "broken json", content: `{"locations": [`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o600))

			got, err := readConfig(path)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestReadConfigMissingFile(t *testing.T) {
        _, err := readConfig(filepath.Join(t.TempDir(), "nope.json"))
        assert.ErrorIs(t, err, os.ErrNotExist)
}