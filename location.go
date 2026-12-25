package main

type Location struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

type config struct {
	Locations []Location `json:"locations"`
}
