// Package hostup implements the libdns interfaces for the HostUp DNS API.
//
// API reference (verified against the live API):
//
//	Base:   https://cloud.hostup.se/api
//	Auth:   Authorization: Bearer <API_KEY>   (scopes: read:dns, write:dns, read:domains)
//	Zones:  GET    /dns/zones                       -> {data:{zones:[{domain_id,domain}]}}
//	List:   GET    /dns/zones/{zone_id}/records     -> {data:{zone:{records:[{id,type,name,value,ttl}]}}}
//	                                                    name is a FQDN; TXT value is quoted
//	Add:    POST   /dns/zones/{zone_id}/records     body {name,type,value,ttl}; name relative to zone ("@" apex)
//	Delete: DELETE /dns/zones/{zone_id}/records/{record_id}
//
// zone_id in the path is the zones list's "domain_id". Record ids are opaque
// strings ("drr_..."). Responses carry a top-level "success" boolean.
package hostup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const defaultBaseURL = "https://cloud.hostup.se/api"

// Provider facilitates DNS record manipulation with HostUp.
type Provider struct {
	// APIToken is a HostUp API key with read:dns, write:dns and read:domains
	// scopes. Create one at https://cloud.hostup.se/api-management.
	APIToken string `json:"api_token,omitempty"`

	// APIBase optionally overrides the API base URL. Defaults to
	// https://cloud.hostup.se/api.
	APIBase string `json:"api_base,omitempty"`

	client http.Client
}

// apiZone is one entry of data.zones in GET /dns/zones.
type apiZone struct {
	DomainID string `json:"domain_id"`
	Domain   string `json:"domain"`
}

type zonesResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Zones []apiZone `json:"zones"`
	} `json:"data"`
}

// apiRecord is one entry of data.zone.records. Name is a FQDN; for TXT the
// Value is wrapped in double quotes by the API.
type apiRecord struct {
	ID    string      `json:"id"`
	Name  string      `json:"name"`
	Type  string      `json:"type"`
	Value string      `json:"value"`
	TTL   json.Number `json:"ttl"`
}

type recordsResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Zone struct {
			Records []apiRecord `json:"records"`
		} `json:"zone"`
	} `json:"data"`
}

func (r apiRecord) ttlDuration() time.Duration {
	if r.TTL == "" {
		return 0
	}
	n, err := r.TTL.Int64()
	if err != nil {
		return 0
	}
	return time.Duration(n) * time.Second
}

func (p *Provider) baseURL() string {
	if p.APIBase != "" {
		return strings.TrimRight(p.APIBase, "/")
	}
	return defaultBaseURL
}

// doRequest performs an authenticated HTTP request and returns the raw body.
// It errors on any non-2xx status or a top-level "success":false in the body.
func (p *Provider) doRequest(ctx context.Context, method, path string, body any) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, p.baseURL()+path, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.APIToken)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("hostup API %s %s: status %d: %s",
			method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if bytes.Contains(data, []byte(`"success":false`)) {
		return nil, fmt.Errorf("hostup API %s %s: request unsuccessful: %s",
			method, path, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// findZoneID resolves a zone (FQDN, e.g. "example.com.") to its HostUp zone id
// (the "domain_id"). It prefers an exact match, else the longest matching
// parent zone.
func (p *Provider) findZoneID(ctx context.Context, zone string) (id, name string, err error) {
	want := strings.ToLower(strings.TrimSuffix(zone, "."))

	data, err := p.doRequest(ctx, http.MethodGet, "/dns/zones", nil)
	if err != nil {
		return "", "", err
	}
	var zr zonesResponse
	if err := json.Unmarshal(data, &zr); err != nil {
		return "", "", fmt.Errorf("parsing zones response: %w", err)
	}

	var bestID, bestName string
	for _, z := range zr.Data.Zones {
		zd := strings.ToLower(strings.TrimSuffix(z.Domain, "."))
		if zd == "" || z.DomainID == "" {
			continue
		}
		if zd == want {
			return z.DomainID, zd, nil
		}
		if strings.HasSuffix(want, "."+zd) && len(zd) > len(bestName) {
			bestID, bestName = z.DomainID, zd
		}
	}
	if bestName != "" {
		return bestID, bestName, nil
	}
	return "", "", fmt.Errorf("no HostUp zone found for %q", zone)
}

// listAPIRecords returns all records of a zone (names are FQDNs).
func (p *Provider) listAPIRecords(ctx context.Context, zoneID string) ([]apiRecord, error) {
	data, err := p.doRequest(ctx, http.MethodGet, "/dns/zones/"+zoneID+"/records", nil)
	if err != nil {
		return nil, err
	}
	var rr recordsResponse
	if err := json.Unmarshal(data, &rr); err != nil {
		return nil, fmt.Errorf("parsing records response: %w", err)
	}
	return rr.Data.Zone.Records, nil
}

// recordValue normalizes a value read from the API. HostUp wraps TXT values in
// double quotes; libdns expects the unquoted text.
func recordValue(typ, value string) string {
	if strings.EqualFold(typ, "TXT") && len(value) >= 2 &&
		strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		return value[1 : len(value)-1]
	}
	return value
}

// nameForAPI converts a zone-relative libdns name to the form HostUp expects on
// writes ("@" for the apex).
func nameForAPI(name string) string {
	name = strings.TrimSuffix(name, ".")
	if name == "" {
		return "@"
	}
	return name
}

// normName normalizes a zone-relative name for comparison.
func normName(name string) string {
	name = strings.TrimSuffix(name, ".")
	if name == "" {
		return "@"
	}
	return name
}

func ttlSeconds(d time.Duration) int {
	s := int(d.Seconds())
	if s <= 0 {
		return 60
	}
	return s
}
