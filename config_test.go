package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadConfig(t *testing.T) {
	const houston = `{"name": "houston", "lat": 29.76, "lon": -95.37}`

	tests := []struct {
		name    string
		content string
		want    config
		wantErr string // empty means no error
	}{
		{
			name: "valid",
			content: `{
				"title": "Run pace",
				"locations": [` + houston + `]
			}`,
			want: config{
				Title:     "Run pace",
				Locations: []Location{{Name: "houston", Lat: 29.76, Lon: -95.37}},
			},
		},
		{
			name:    "broken json",
			content: `{"locations": [`,
			wantErr: "parse json",
		},
		{
			name:    "no title",
			content: `{"locations": [` + houston + `]}`,
			wantErr: "title is missing",
		},
		{
			name:    "no locations",
			content: `{"title": "Run pace"}`,
			wantErr: "locations is empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			require.NoError(t, os.WriteFile(path, []byte(tt.content), 0o600))

			got, err := readConfig(path)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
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
