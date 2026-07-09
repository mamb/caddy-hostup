package hostup

import (
	"context"
	"net/http"
	"strings"

	"github.com/libdns/libdns"
)

// GetRecords lists all the records in the zone.
func (p *Provider) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	zoneID, _, err := p.findZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	apiRecs, err := p.listAPIRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}

	recs := make([]libdns.Record, 0, len(apiRecs))
	for _, r := range apiRecs {
		rr := libdns.RR{
			Name: libdns.RelativeName(strings.TrimSuffix(r.Name, "."), zone),
			Type: r.Type,
			Data: recordValue(r.Type, r.Value),
			TTL:  r.ttlDuration(),
		}
		rec, _ := rr.Parse()
		recs = append(recs, rec)
	}
	return recs, nil
}

// AppendRecords adds records to the zone. It returns the records that were added.
func (p *Provider) AppendRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zoneID, _, err := p.findZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}

	created := make([]libdns.Record, 0, len(records))
	for _, rec := range records {
		rr := rec.RR()
		body := map[string]any{
			"name":  nameForAPI(rr.Name),
			"type":  strings.ToUpper(rr.Type),
			"value": rr.Data,
			"ttl":   ttlSeconds(rr.TTL),
		}
		if _, err := p.doRequest(ctx, http.MethodPost, "/dns/zones/"+zoneID+"/records", body); err != nil {
			return created, err
		}
		parsed, _ := rr.Parse()
		created = append(created, parsed)
	}
	return created, nil
}

// SetRecords sets the records in the zone, replacing any existing records of the
// same name and type, and creating new ones. It returns the records that were set.
func (p *Provider) SetRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zoneID, _, err := p.findZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}

	type key struct{ name, typ string }
	desired := make(map[key]bool)
	for _, rec := range records {
		rr := rec.RR()
		desired[key{normName(rr.Name), strings.ToUpper(rr.Type)}] = true
	}

	existing, err := p.listAPIRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}
	for _, ex := range existing {
		k := key{
			normName(libdns.RelativeName(strings.TrimSuffix(ex.Name, "."), zone)),
			strings.ToUpper(ex.Type),
		}
		if !desired[k] {
			continue
		}
		if _, err := p.doRequest(ctx, http.MethodDelete, "/dns/zones/"+zoneID+"/records/"+ex.ID, nil); err != nil {
			return nil, err
		}
	}

	return p.AppendRecords(ctx, zone, records)
}

// DeleteRecords deletes the specified records from the zone. It returns the
// records that were deleted. A record matches on name and type; if a value is
// provided it must match too.
func (p *Provider) DeleteRecords(ctx context.Context, zone string, records []libdns.Record) ([]libdns.Record, error) {
	zoneID, _, err := p.findZoneID(ctx, zone)
	if err != nil {
		return nil, err
	}
	existing, err := p.listAPIRecords(ctx, zoneID)
	if err != nil {
		return nil, err
	}

	deleted := make([]libdns.Record, 0, len(records))
	for _, rec := range records {
		rr := rec.RR()
		tName := normName(rr.Name)
		tType := strings.ToUpper(rr.Type)

		for _, ex := range existing {
			if !strings.EqualFold(ex.Type, tType) {
				continue
			}
			exName := normName(libdns.RelativeName(strings.TrimSuffix(ex.Name, "."), zone))
			if exName != tName {
				continue
			}
			if rr.Data != "" && recordValue(ex.Type, ex.Value) != rr.Data {
				continue
			}
			if _, err := p.doRequest(ctx, http.MethodDelete, "/dns/zones/"+zoneID+"/records/"+ex.ID, nil); err != nil {
				return deleted, err
			}
			parsed, _ := rr.Parse()
			deleted = append(deleted, parsed)
		}
	}
	return deleted, nil
}

// Interface guards
var (
	_ libdns.RecordGetter   = (*Provider)(nil)
	_ libdns.RecordAppender = (*Provider)(nil)
	_ libdns.RecordSetter   = (*Provider)(nil)
	_ libdns.RecordDeleter  = (*Provider)(nil)
)
