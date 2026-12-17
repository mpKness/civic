package geo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Layer says where to download one boundary layer: an ArcGIS REST layer
// (FeatureServer or MapServer) that answers /query with f=geojson.
type Layer struct {
	ID    string `json:"id"`    // stable key used by the API and UI
	Label string `json:"label"` // shown to people, e.g. "Portland council district"
	URL   string `json:"url"`   // the layer, e.g. .../FeatureServer/0
	// NameFields are tried in order; the first non-empty one names the area.
	NameFields []string `json:"name_fields"`
	// Number keeps only the digits of the name ("District 3" -> "3").
	Number bool `json:"number,omitempty"`
	// Extra copies other public attributes: output key -> candidate fields.
	Extra       map[string][]string `json:"extra,omitempty"`
	Where       string              `json:"where,omitempty"` // default 1=1
	Attribution string              `json:"attribution"`
}

// DefaultLayers are public layers from the City of Portland (PortlandMaps
// open data) and Oregon Metro (RLIS open data). None needs a key.
var DefaultLayers = []Layer{
	{
		ID: "council_district", Label: "Portland City Council district",
		URL:        "https://www.portlandmaps.com/od/rest/services/COP_OpenData_Boundary/MapServer/1413",
		NameFields: []string{"DISTRICT"}, Number: true,
		Attribution: "City of Portland, PortlandMaps open data",
	},
	{
		ID: "neighborhood", Label: "Neighborhood",
		URL:         "https://services2.arcgis.com/McQ0OlIABe29rJJy/arcgis/rest/services/Neighborhood_Organizations/FeatureServer/0",
		NameFields:  []string{"NAME"},
		Extra:       map[string][]string{"jurisdiction": {"JURIS", "JURISDICTION"}},
		Attribution: "Oregon Metro, RLIS open data",
	},
	{
		ID: "city", Label: "City",
		URL:         "https://drcqawa.oregonmetro.gov/arcgis/rest/services/OpenData/BoundaryData/MapServer/0",
		NameFields:  []string{"CITYNAME", "NAME"},
		Attribution: "Oregon Metro, RLIS open data",
	},
	{
		ID: "county", Label: "County",
		URL:         "https://services2.arcgis.com/McQ0OlIABe29rJJy/arcgis/rest/services/County_Lines_poly/FeatureServer/0",
		NameFields:  []string{"COUNTY", "NAME", "COUNTY_NAME", "CNTY_NAME"},
		Attribution: "Oregon Metro, RLIS open data",
	},
	{
		ID: "metro_district", Label: "Metro Council district",
		URL:        "https://services2.arcgis.com/McQ0OlIABe29rJJy/arcgis/rest/services/Metro_Council_Districts/FeatureServer/0",
		NameFields: []string{"DISTRICT"}, Number: true,
		Extra:       map[string][]string{"councilor": {"NAME"}},
		Attribution: "Oregon Metro, RLIS open data",
	},
	{
		ID: "zip", Label: "ZIP code",
		URL:         "https://services2.arcgis.com/McQ0OlIABe29rJJy/arcgis/rest/services/ZIP_Codes/FeatureServer/0",
		NameFields:  []string{"ZIPCODE", "ZIP", "ZIP_CODE", "ZCTA5CE10", "NAME"},
		Attribution: "Oregon Metro, RLIS open data",
	},
}

// LoadLayers reads a JSON array of Layer, to replace DefaultLayers.
func LoadLayers(path string) ([]Layer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ls []Layer
	if err := json.Unmarshal(b, &ls); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, l := range ls {
		if l.ID == "" || l.URL == "" || len(l.NameFields) == 0 {
			return nil, fmt.Errorf("%s: every layer needs id, url and name_fields", path)
		}
	}
	return ls, nil
}

// Getter fetches a URL and returns its body. In civic it is the polite
// fetch client (User-Agent, robots.txt, rate limit, cache).
type Getter func(ctx context.Context, url string) ([]byte, error)

// PageSize is how many features to ask for per request. ArcGIS servers cap
// this (often 1000 or 2000); a smaller cap just means more pages.
const PageSize = 500

// maxPages stops a server that keeps saying "there's more" from looping forever.
const maxPages = 100

// QueryURL is the URL of one page of a layer's features as GeoJSON in WGS 84,
// lightly simplified (to about a metre) to keep the file small.
func (l Layer) QueryURL(offset int) string {
	where := l.Where
	if where == "" {
		where = "1=1"
	}
	q := url.Values{}
	q.Set("where", where)
	q.Set("outFields", "*")
	q.Set("returnGeometry", "true")
	q.Set("outSR", "4326")
	q.Set("geometryPrecision", "6")
	q.Set("maxAllowableOffset", "0.00001")
	q.Set("resultOffset", strconv.Itoa(offset))
	q.Set("resultRecordCount", strconv.Itoa(PageSize))
	q.Set("f", "geojson")
	return strings.TrimRight(l.URL, "/") + "/query?" + q.Encode()
}

type geojsonPage struct {
	Type     string `json:"type"`
	Features []struct {
		Geometry   json.RawMessage            `json:"geometry"`
		Properties map[string]json.RawMessage `json:"properties"`
	} `json:"features"`
	Properties struct {
		ExceededTransferLimit bool `json:"exceededTransferLimit"`
	} `json:"properties"`
	ExceededTransferLimit bool `json:"exceededTransferLimit"`
	Error                 *struct {
		Code    int      `json:"code"`
		Message string   `json:"message"`
		Details []string `json:"details"`
	} `json:"error"`
}

// Download fetches every feature of every layer.
func Download(ctx context.Context, get Getter, layers []Layer, now time.Time) (*File, error) {
	f := &File{FetchedAt: now.UTC()}
	for _, l := range layers {
		ld, err := DownloadLayer(ctx, get, l)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", l.ID, err)
		}
		f.Layers = append(f.Layers, *ld)
	}
	return f, nil
}

// DownloadLayer fetches every feature of one layer, page by page.
func DownloadLayer(ctx context.Context, get Getter, l Layer) (*LayerData, error) {
	ld := &LayerData{ID: l.ID, Label: l.Label, Source: l.URL, Attribution: l.Attribution, Features: []FeatureData{}}
	for page, offset := 0, 0; ; page++ {
		if page == maxPages {
			return nil, fmt.Errorf("more than %d pages; stopping", maxPages)
		}
		body, err := get(ctx, l.QueryURL(offset))
		if err != nil {
			return nil, err
		}
		var p geojsonPage
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("not GeoJSON: %w", err)
		}
		if p.Error != nil {
			return nil, fmt.Errorf("server error %d: %s %s", p.Error.Code, p.Error.Message, strings.Join(p.Error.Details, "; "))
		}
		if p.Type != "FeatureCollection" {
			return nil, errors.New("not a GeoJSON FeatureCollection")
		}
		for _, ft := range p.Features {
			props := stringProps(ft.Properties)
			name := first(props, l.NameFields)
			if l.Number {
				name = digits(name)
			}
			if name == "" {
				continue // unnamed slivers are no use for a lookup
			}
			fd := FeatureData{Name: name, Geometry: ft.Geometry}
			for key, fields := range l.Extra {
				if v := first(props, fields); v != "" {
					if fd.Extra == nil {
						fd.Extra = map[string]string{}
					}
					fd.Extra[key] = v
				}
			}
			if _, err := parseGeometry(ft.Geometry); err != nil {
				return nil, fmt.Errorf("%q: %w", name, err)
			}
			ld.Features = append(ld.Features, fd)
		}
		more := p.Properties.ExceededTransferLimit || p.ExceededTransferLimit
		if len(p.Features) == 0 || (!more && len(p.Features) < PageSize) {
			break
		}
		offset += len(p.Features)
	}
	if len(ld.Features) == 0 {
		return nil, fmt.Errorf("no named areas found (check name_fields %v)", l.NameFields)
	}
	return ld, nil
}

// stringProps turns attribute values into strings, ignoring nulls.
func stringProps(in map[string]json.RawMessage) map[string]string {
	out := make(map[string]string, len(in))
	for k, raw := range in {
		var v any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if dec.Decode(&v) != nil {
			continue
		}
		switch t := v.(type) {
		case string:
			out[strings.ToUpper(k)] = strings.TrimSpace(t)
		case json.Number:
			out[strings.ToUpper(k)] = t.String()
		}
	}
	return out
}

// first returns the first non-empty field, matching names case-insensitively.
func first(props map[string]string, fields []string) string {
	for _, f := range fields {
		if v := props[strings.ToUpper(f)]; v != "" {
			return v
		}
	}
	return ""
}

var digitsRe = regexp.MustCompile(`\d+`)

func digits(s string) string {
	m := digitsRe.FindString(s)
	if m == "" {
		return ""
	}
	n, err := strconv.Atoi(m)
	if err != nil {
		return m
	}
	return strconv.Itoa(n) // "03" -> "3"
}
