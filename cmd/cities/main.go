// Command cities downloads the places with at least 15,000 people from GeoNames
// (https://www.geonames.org, CC BY 4.0) and prints them for internal/store/cities.csv:
//
//	go run ./cmd/cities > /tmp/cities.csv && mv /tmp/cities.csv internal/store/
package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const geoNames = "https://download.geonames.org/export/dump/"

type city struct {
	name       string
	region     string // the state in the US, such as TX, and the country elsewhere
	inUS       bool
	lat, lon   float64
	timezone   string
	population int
}

func main() {
	if err := run(os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(out io.Writer) error {
	archive, err := download("cities15000.zip")
	if err != nil {
		return err
	}
	places, err := unzip(archive, "cities15000.txt")
	if err != nil {
		return err
	}
	countries, err := download("countryInfo.txt")
	if err != nil {
		return err
	}
	cities, err := parse(string(places), countryNames(string(countries)))
	if err != nil {
		return err
	}
	return write(out, cities)
}

func download(file string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(geoNames + file)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: status %s", file, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func unzip(data []byte, file string) ([]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	f, err := archive.Open(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(f)
}

// countryNames reads countryInfo.txt into a map, such as TH: Thailand.
func countryNames(text string) map[string]string {
	names := map[string]string{}
	for line := range strings.Lines(text) {
		if f := strings.Split(line, "\t"); len(f) > 4 && !strings.HasPrefix(line, "#") {
			names[f[0]] = strings.TrimSpace(f[4])
		}
	}
	return names
}

// notCities are the kinds of places to leave out outside the US: parts of a
// city, and places where nobody lives anymore.
var notCities = []string{"PPLX", "PPLQ", "PPLH", "PPLW", "PPLCH"}

// parse reads the places, and sorts them by region and name, with the US first.
// Some regions have the same name twice, and then it keeps the biggest.
// The columns are explained at https://download.geonames.org/export/dump/readme.txt
func parse(text string, countries map[string]string) ([]city, error) {
	biggest := map[string]city{} // by name and region
	for line := range strings.Lines(text) {
		f := strings.Split(line, "\t")
		if len(f) < 19 {
			return nil, fmt.Errorf("line has %d columns: %q", len(f), line)
		}
		c := city{name: f[1], region: f[10], inUS: f[8] == "US", timezone: f[17]}
		if !c.inUS {
			if slices.Contains(notCities, f[7]) {
				continue
			}
			c.name, _, _ = strings.Cut(f[1], ",") // links end the name at the first comma
			c.region = countries[f[8]]
			if c.region == "" {
				return nil, fmt.Errorf("unknown country %q", f[8])
			}
		}
		var err1, err2, err3 error
		c.lat, err1 = strconv.ParseFloat(f[4], 64)
		c.lon, err2 = strconv.ParseFloat(f[5], 64)
		c.population, err3 = strconv.Atoi(f[14])
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, fmt.Errorf("%s, %s: %w", c.name, c.region, err)
		}

		key := strings.ToLower(c.name + "," + c.region)
		if old, ok := biggest[key]; !ok || c.population > old.population {
			biggest[key] = c
		}
	}

	var us, world []city
	for _, c := range biggest {
		if c.inUS {
			us = append(us, c)
		} else {
			world = append(world, c)
		}
	}
	byRegion := func(a, b city) int {
		return cmp.Or(cmp.Compare(a.region, b.region), cmp.Compare(a.name, b.name))
	}
	slices.SortFunc(us, byRegion)
	slices.SortFunc(world, byRegion)
	return append(us, world...), nil
}

func write(w io.Writer, cities []city) error {
	rows := [][]string{{"name", "state", "lat", "lon", "timezone", "population"}}
	for _, c := range cities {
		rows = append(rows, []string{
			c.name, c.region,
			strconv.FormatFloat(c.lat, 'f', 4, 64), strconv.FormatFloat(c.lon, 'f', 4, 64),
			c.timezone, strconv.Itoa(c.population),
		})
	}
	return csv.NewWriter(w).WriteAll(rows)
}
