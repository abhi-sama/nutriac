package compiler

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"fmt"
	"io"
	"sync"
	"time"
)

//go:embed tzdata/2026c.gz
var pinnedZoneData []byte

type datetimeZone struct {
	raw  []byte
	once sync.Once
	loc  *time.Location
	err  error
}

var datetimeZones struct {
	once  sync.Once
	zones map[string]*datetimeZone
	err   error
}

func lookupDatetimeZone(name string) (*time.Location, bool, error) {
	datetimeZones.once.Do(func() {
		datetimeZones.zones, datetimeZones.err = unpackDatetimeZones(pinnedZoneData)
	})
	if datetimeZones.err != nil {
		return nil, false, datetimeZones.err
	}
	zone, ok := datetimeZones.zones[name]
	if !ok {
		return nil, false, nil
	}
	zone.once.Do(func() {
		// The lookup key, not Location.String, supplies the original alias in
		// Format. Byte-identical zone files can therefore share a cache entry.
		zone.loc, zone.err = time.LoadLocationFromTZData(name, zone.raw)
	})
	return zone.loc, true, zone.err
}

func unpackDatetimeZones(data []byte) (map[string]*datetimeZone, error) {
	const maxBytes = 1 << 20 // Internal bound for the release-owned archive.
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	payload, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return nil, err
	}
	bad := fmt.Errorf("invalid embedded time-zone archive")
	if len(payload) < 8 || len(payload) > maxBytes || string(payload[:4]) != "NTZ1" {
		return nil, bad
	}
	fileCount := int(binary.BigEndian.Uint16(payload[4:6]))
	nameCount := int(binary.BigEndian.Uint16(payload[6:8]))
	if fileCount == 0 || nameCount == 0 {
		return nil, bad
	}
	payload = payload[8:]
	files := make([]datetimeZone, fileCount)
	for i := range files {
		if len(payload) < 2 {
			return nil, bad
		}
		n := int(binary.BigEndian.Uint16(payload[:2]))
		payload = payload[2:]
		if n < 4 || len(payload) < n || string(payload[:4]) != "TZif" {
			return nil, bad
		}
		files[i].raw, payload = payload[:n], payload[n:]
	}
	zones := make(map[string]*datetimeZone, nameCount)
	for i := 0; i < nameCount; i++ {
		if len(payload) < 3 {
			return nil, bad
		}
		n := int(payload[0])
		index := int(binary.BigEndian.Uint16(payload[1:3]))
		payload = payload[3:]
		if n == 0 || len(payload) < n || index >= len(files) {
			return nil, bad
		}
		name := string(payload[:n])
		if _, exists := zones[name]; exists {
			return nil, bad
		}
		zones[name], payload = &files[index], payload[n:]
	}
	if len(payload) != 0 {
		return nil, bad
	}
	return zones, nil
}
