package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"unicode/utf8"

	"github.com/nutria-lang/nutriac/compiler"
)

const capabilitiesLimit = 64 << 10

type cliCapabilities struct {
	read, create, env, httpsGet []string
	clock                       bool
}

func loadCapabilities(path string) (cliCapabilities, error) {
	// The policy is caller-selected configuration, not a script data grant.
	info, err := os.Stat(path)
	if err != nil {
		return cliCapabilities{}, fmt.Errorf("cannot stat capabilities file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return cliCapabilities{}, fmt.Errorf("capabilities file must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return cliCapabilities{}, fmt.Errorf("cannot open capabilities file: %w", err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return cliCapabilities{}, fmt.Errorf("capabilities file must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, capabilitiesLimit+1))
	if err != nil {
		return cliCapabilities{}, fmt.Errorf("cannot read capabilities file: %w", err)
	}
	if len(data) > capabilitiesLimit {
		return cliCapabilities{}, fmt.Errorf("capabilities file exceeds 64 KiB")
	}
	return parseCapabilities(data)
}

func parseCapabilities(data []byte) (cliCapabilities, error) {
	var p cliCapabilities
	if !utf8.Valid(data) || !json.Valid(data) || !policyUnicodeScalars(data) {
		return p, fmt.Errorf("expected one valid UTF-8 JSON document with no unpaired surrogate escapes")
	}
	var version bool
	err := policyObject(data, "policy", func(key string, value json.RawMessage) error {
		switch key {
		case "version":
			if !bytes.Equal(value, []byte("1")) {
				return fmt.Errorf("version must be the integer 1")
			}
			version = true
		case "fs":
			return policyObject(value, "fs", func(key string, value json.RawMessage) error {
				switch key {
				case "read":
					var err error
					p.read, err = policyStrings(value, "fs.read")
					if err == nil && compiler.ValidateReadGrants(p.read) != nil {
						return fmt.Errorf("fs.read must contain exact script-relative file paths")
					}
					return err
				case "create":
					var err error
					p.create, err = policyStrings(value, "fs.create")
					if err == nil && compiler.ValidateCreateGrants(p.create) != nil {
						return fmt.Errorf("fs.create must contain exact script-relative file paths")
					}
					return err
				default:
					return unknownPolicyField("fs", key)
				}
			})
		case "env":
			return policyObject(value, "env", func(key string, value json.RawMessage) error {
				if key != "read" {
					return unknownPolicyField("env", key)
				}
				var err error
				p.env, err = policyStrings(value, "env.read")
				if err == nil && compiler.ValidateEnvGrants(p.env) != nil {
					return fmt.Errorf("env.read requires at most 64 portable environment variable names")
				}
				return err
			})
		case "clock":
			return policyObject(value, "clock", func(key string, value json.RawMessage) error {
				if key != "read" {
					return unknownPolicyField("clock", key)
				}
				switch string(value) {
				case "true":
					p.clock = true
				case "false":
					p.clock = false
				default:
					return fmt.Errorf("clock.read must be a Boolean")
				}
				return nil
			})
		case "net":
			return policyObject(value, "net", func(key string, value json.RawMessage) error {
				if key != "https" {
					return unknownPolicyField("net", key)
				}
				var rules []json.RawMessage
				if err := policyArray(value, "net.https", &rules); err != nil {
					return err
				}
				for i, rule := range rules {
					host, err := policyHTTPSRule(rule, fmt.Sprintf("net.https[%d]", i))
					if err != nil {
						return err
					}
					p.httpsGet = append(p.httpsGet, host)
				}
				return nil
			})
		default:
			return unknownPolicyField("policy", key)
		}
		return nil
	})
	if err != nil {
		return cliCapabilities{}, err
	}
	if !version {
		return cliCapabilities{}, fmt.Errorf("missing required field version")
	}
	return p, nil
}

func policyHTTPSRule(data json.RawMessage, field string) (string, error) {
	var host string
	var methods bool
	err := policyObject(data, field, func(key string, value json.RawMessage) error {
		switch key {
		case "host":
			if len(value) == 0 || value[0] != '"' || json.Unmarshal(value, &host) != nil || !compiler.ValidExactHTTPSHost(host) {
				return fmt.Errorf("%s.host must be an exact hostname or IP address (not all)", field)
			}
		case "methods":
			values, err := policyStrings(value, field+".methods")
			if err != nil {
				return err
			}
			if len(values) != 1 || values[0] != "GET" {
				return fmt.Errorf("%s.methods must be [\"GET\"]; no other HTTPS methods are available", field)
			}
			methods = true
		default:
			return unknownPolicyField(field, key)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if host == "" || !methods {
		return "", fmt.Errorf("%s requires both host and methods", field)
	}
	return host, nil
}

func policyStrings(data json.RawMessage, field string) ([]string, error) {
	var items []json.RawMessage
	if err := policyArray(data, field, &items); err != nil {
		return nil, err
	}
	values := make([]string, len(items))
	for i, item := range items {
		// Unmarshal accepts null into a string. A grant must be a JSON string.
		if len(item) == 0 || item[0] != '"' || json.Unmarshal(item, &values[i]) != nil {
			return nil, fmt.Errorf("%s[%d] must be a string", field, i)
		}
	}
	return values, nil
}

func policyArray(data json.RawMessage, field string, items *[]json.RawMessage) error {
	if len(data) == 0 || data[0] != '[' || json.Unmarshal(data, items) != nil {
		return fmt.Errorf("%s must be an array", field)
	}
	return nil
}

// Decode each key before checking for duplicates, including escaped spellings.
func policyObject(data []byte, field string, visit func(string, json.RawMessage) error) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("%s must be an object", field)
	}
	seen := make(map[string]bool)
	for d.More() {
		t, err := d.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return fmt.Errorf("%s contains an invalid key", field)
		}
		if seen[key] {
			return fmt.Errorf("%s contains duplicate key %q", field, key)
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return fmt.Errorf("%s contains an invalid value", field)
		}
		if err := visit(key, value); err != nil {
			return err
		}
	}
	return nil
}

func unknownPolicyField(field, key string) error {
	return fmt.Errorf("%s contains unknown field %q", field, key)
}

// JSON syntax is already validated. Do not let encoding/json silently turn an
// unpaired surrogate into a different grant containing U+FFFD.
func policyUnicodeScalars(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' {
			continue
		}
		first, _ := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		i += 4
		switch {
		case first >= 0xDC00 && first <= 0xDFFF:
			return false
		case first >= 0xD800 && first <= 0xDBFF:
			if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
				return false
			}
			second, _ := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
			if second < 0xDC00 || second > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}
