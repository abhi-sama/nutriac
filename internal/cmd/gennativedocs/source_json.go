package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// DisallowUnknownFields alone permits repeated keys (including case variants
// decoded to the same struct field). Check each object before typed decoding.
func rejectDuplicateKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := checkJSONValue(dec, 0); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected trailing source data")
	}
	return nil
}

func checkJSONValue(dec *json.Decoder, depth int) error {
	if depth > 64 {
		return fmt.Errorf("source JSON nesting exceeds 64")
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('{'):
		// Small local source objects: EqualFold also catches aliases that
		// encoding/json's case-insensitive struct lookup treats as identical.
		var keys []string
		for dec.More() {
			t, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := t.(string)
			if !ok {
				return fmt.Errorf("expected object key")
			}
			for _, prior := range keys {
				if strings.EqualFold(prior, key) {
					return fmt.Errorf("duplicate JSON key %q at byte %d", key, dec.InputOffset())
				}
			}
			keys = append(keys, key)
			if err := checkJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for dec.More() {
			if err := checkJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = dec.Token()
	return err
}
