package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// place returns a line of cities15000.txt with the columns that parse reads.
func place(name, kind, country, region, population string) string {
	f := make([]string, 19)
	f[1], f[4], f[5], f[7], f[8], f[10] = name, "1.28967", "103.85007", kind, country, region
	f[14], f[17] = population, "Asia/Singapore"
	return strings.Join(f, "\t") + "\n"
}

func TestParse(t *testing.T) {
	countries := countryNames("#ISO\tISO3\nVN\tVNM\t704\tVM\tVietnam\tHanoi\nJP\tJPN\t392\tJA\tJapan\tTokyo\n")
	cities, err := parse(
		place("Đà Nẵng", "PPLA", "VN", "78", "1276000")+
			place("Cañon City", "PPLA2", "US", "CO", "16400")+
			place("Waikīkī", "PPLX", "US", "HI", "30000")+
			place("Setagaya", "PPLX", "JP", "40", "940071")+ // part of Tokyo
			place("Misato, Saitama", "PPL", "JP", "34", "142145")+
			place("Misato", "PPL", "JP", "24", "20000"), // a smaller one
		countries)
	require.NoError(t, err)

	var out strings.Builder
	require.NoError(t, write(&out, cities))
	assert.Equal(t, `name,state,lat,lon,timezone,population
Cañon City,CO,1.2897,103.8501,Asia/Singapore,16400
Waikīkī,HI,1.2897,103.8501,Asia/Singapore,30000
Misato,Japan,1.2897,103.8501,Asia/Singapore,142145
Đà Nẵng,Vietnam,1.2897,103.8501,Asia/Singapore,1276000
`, out.String())
}

func TestParseErrors(t *testing.T) {
	tests := []struct{ name, text, wantErr string }{
		{"wrong file", "<html>\n", "line has 1 columns"},
		{"unknown country", place("X", "PPL", "XX", "", "20000"), `unknown country "XX"`},
		{"bad population", place("X", "PPL", "US", "TX", "many"), "X, TX: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse(tt.text, nil)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
