package main

// Where an event happens, in the three forms people want it: words
// for people ("the hall, Storgata 1"), a pin for a map, and numbers
// for any other program. The log keeps the pin as a geo: URI (RFC
// 5870); everything else is made from that.
//
// Nothing here asks a map service anything. An organizer pastes a pin
// from whatever map they use, and the server reads the numbers out of
// it. Where a group meets is the group's business, not a geocoder's.

import (
	"fmt"
	"html/template"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	// "59.9139, 10.7522" or "59.9139 10.7522", alone.
	barePin = regexp.MustCompile(
		`^\s*(-?\d{1,2}(?:\.\d+)?)\s*[,; ]\s*(-?\d{1,3}(?:\.\d+)?)\s*$`)
	// The same pair inside a link: geo:, Google's @lat,lon and
	// ?q=lat,lon, Apple's ll= and q=, OpenStreetMap's #map=z/lat/lon.
	linkPins = []*regexp.Regexp{
		regexp.MustCompile(`^geo:(-?[\d.]+),(-?[\d.]+)`),
		regexp.MustCompile(`@(-?\d+\.\d+),(-?\d+\.\d+)`),
		regexp.MustCompile(`[?&](?:q|ll|query|daddr|sll)=` +
			`(-?\d+\.\d+)(?:,|%2C)\s*(-?\d+\.\d+)`),
		regexp.MustCompile(`#map=\d+/(-?\d+\.\d+)/(-?\d+\.\d+)`),
	}
	// OpenStreetMap's marker: ?mlat=..&mlon=..
	osmLat = regexp.MustCompile(`[?&]mlat=(-?\d+\.\d+)`)
	osmLon = regexp.MustCompile(`[?&]mlon=(-?\d+\.\d+)`)
)

// readPin finds a latitude and longitude in what an organizer pasted:
// bare numbers, a geo: URI, or a link from a map app.
func readPin(s string) (lat, lon float64, ok bool) {
	s = strings.TrimSpace(s)
	pair := func(a, b string) (float64, float64, bool) {
		x, e1 := strconv.ParseFloat(a, 64)
		y, e2 := strconv.ParseFloat(b, 64)
		good := e1 == nil && e2 == nil &&
			x >= -90 && x <= 90 && y >= -180 && y <= 180
		return x, y, good
	}
	if m := barePin.FindStringSubmatch(s); m != nil {
		return pair(m[1], m[2])
	}
	for _, re := range linkPins {
		if m := re.FindStringSubmatch(s); m != nil {
			return pair(m[1], m[2])
		}
	}
	a, b := osmLat.FindStringSubmatch(s), osmLon.FindStringSubmatch(s)
	if a != nil && b != nil {
		return pair(a[1], b[1])
	}
	return 0, 0, false
}

// parseGeo reads the geo: URI the log keeps, and nothing else.
func parseGeo(s string) (lat, lon float64, ok bool) {
	if !strings.HasPrefix(s, "geo:") {
		return 0, 0, false
	}
	return readPin(s)
}

// geoURI writes a pin the way the log keeps it. Six decimals is ten
// centimetres, which is finer than any door.
func geoURI(lat, lon float64) string {
	return fmt.Sprintf("geo:%s,%s", deg(lat), deg(lon))
}

func deg(f float64) string {
	return strconv.FormatFloat(math.Round(f*1e6)/1e6, 'f', -1, 64)
}

// place is the location as the event page shows it.
type place struct {
	Name, Address string
	Pin           bool
	Lat, Lon      string // as typed into another program
	// geo: URI; phones open their map app. html/template only lets
	// http, https and mailto through on its own; this one we made.
	Geo template.URL
	OSM string // OpenStreetMap, with a marker
}

func placeOf(ev Event) place {
	p := place{Name: ev.Location, Address: ev.Address}
	lat, lon, ok := parseGeo(ev.Coordinates)
	if !ok {
		return p
	}
	p.Pin = true
	p.Lat, p.Lon = deg(lat), deg(lon)
	p.Geo = template.URL(geoURI(lat, lon))
	p.OSM = fmt.Sprintf(
		"https://www.openstreetmap.org/?mlat=%s&mlon=%s#map=17/%s/%s",
		p.Lat, p.Lon, p.Lat, p.Lon)
	return p
}

// Any says whether there is anything to show.
func (p place) Any() bool { return p.Name != "" || p.Address != "" || p.Pin }
