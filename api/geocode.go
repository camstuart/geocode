package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

// Service carries the upstream configuration and HTTP client used to talk to
// Nominatim and the elevation service.
type Service struct {
	client           *http.Client
	nominatimURL     string
	elevationURL     string
	nominatimTimeout time.Duration
	elevationTimeout time.Duration
}

// Address mirrors Nominatim's reverse-geocode `address` object. Fields are
// omitempty because which constituents are present depends on the place type.
type Address struct {
	HouseNumber   string `json:"house_number,omitempty"`
	Road          string `json:"road,omitempty"`
	Neighbourhood string `json:"neighbourhood,omitempty"`
	Suburb        string `json:"suburb,omitempty"`
	Borough       string `json:"borough,omitempty"`
	Village       string `json:"village,omitempty"`
	Town          string `json:"town,omitempty"`
	City          string `json:"city,omitempty"`
	Municipality  string `json:"municipality,omitempty"`
	County        string `json:"county,omitempty"`
	State         string `json:"state,omitempty"`
	Postcode      string `json:"postcode,omitempty"`
	Country       string `json:"country,omitempty"`
	CountryCode   string `json:"country_code,omitempty"`
}

// nominatimResponse is the subset of the reverse-geocode payload we consume.
type nominatimResponse struct {
	DisplayName string  `json:"display_name"`
	Lat         string  `json:"lat"`
	Lon         string  `json:"lon"`
	Address     Address `json:"address"`
	Error       string  `json:"error"`
}

// GeocodeResponse is the combined payload returned to the caller.
type GeocodeResponse struct {
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	FormattedAddress string  `json:"formatted_address"`
	Elevation        float64 `json:"elevation"`
	Address          Address `json:"address"`
}

func (s *Service) handleGeocode(c *gin.Context) {
	lat, lon, err := parseLatLon(c.Query("lat"), c.Query("lon"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	// Fan out: call both upstreams concurrently, each in its own goroutine.
	type geoResult struct {
		resp *nominatimResponse
		err  error
	}
	type elevResult struct {
		elevation float64
		err       error
	}
	geoCh := make(chan geoResult, 1)
	elevCh := make(chan elevResult, 1)

	go func() {
		resp, err := s.reverseGeocode(ctx, lat, lon)
		geoCh <- geoResult{resp, err}
	}()
	go func() {
		elev, err := s.lookupElevation(ctx, lat, lon)
		elevCh <- elevResult{elev, err}
	}()

	geo := <-geoCh
	elev := <-elevCh

	if geo.err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "geocoding failed: " + geo.err.Error()})
		return
	}
	if elev.err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "elevation lookup failed: " + elev.err.Error()})
		return
	}

	// Compose a de-duplicated address from the constituents; fall back to
	// Nominatim's raw display_name only if we couldn't build anything.
	formatted := formatAddress(geo.resp.Address)
	if formatted == "" {
		formatted = geo.resp.DisplayName
	}

	c.JSON(http.StatusOK, GeocodeResponse{
		Latitude:         lat,
		Longitude:        lon,
		FormattedAddress: formatted,
		Elevation:        elev.elevation,
		Address:          geo.resp.Address,
	})
}

func parseLatLon(latStr, lonStr string) (float64, float64, error) {
	if latStr == "" || lonStr == "" {
		return 0, 0, fmt.Errorf("both 'lat' and 'lon' query parameters are required")
	}
	lat, err := strconv.ParseFloat(latStr, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid 'lat': %q", latStr)
	}
	lon, err := strconv.ParseFloat(lonStr, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid 'lon': %q", lonStr)
	}
	if lat < -90 || lat > 90 {
		return 0, 0, fmt.Errorf("'lat' must be between -90 and 90")
	}
	if lon < -180 || lon > 180 {
		return 0, 0, fmt.Errorf("'lon' must be between -180 and 180")
	}
	return lat, lon, nil
}

// reverseGeocode calls Nominatim's /reverse endpoint.
func (s *Service) reverseGeocode(ctx context.Context, lat, lon float64) (*nominatimResponse, error) {
	q := url.Values{}
	q.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
	q.Set("lon", strconv.FormatFloat(lon, 'f', -1, 64))
	q.Set("format", "jsonv2")
	endpoint := s.nominatimURL + "/reverse?" + q.Encode()

	ctx, cancel := context.WithTimeout(ctx, s.nominatimTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nominatim returned %d: %s", resp.StatusCode, string(body))
	}

	var out nominatimResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decoding nominatim response: %w", err)
	}
	// Nominatim returns 200 with an {"error": ...} body when no address is found.
	if out.Error != "" {
		return nil, fmt.Errorf("nominatim: %s", out.Error)
	}
	return &out, nil
}

// lookupElevation calls the elevation service, which takes a JSON array of
// [lat, lon] pairs and returns a parallel array of elevations (metres).
func (s *Service) lookupElevation(ctx context.Context, lat, lon float64) (float64, error) {
	payload, err := json.Marshal([][2]float64{{lat, lon}})
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithTimeout(ctx, s.elevationTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.elevationURL+"/", bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("elevation service returned %d: %s", resp.StatusCode, string(body))
	}

	var elevations []float64
	if err := json.Unmarshal(body, &elevations); err != nil {
		return 0, fmt.Errorf("decoding elevation response: %w", err)
	}
	if len(elevations) == 0 {
		return 0, fmt.Errorf("elevation service returned no data")
	}
	return elevations[0], nil
}
