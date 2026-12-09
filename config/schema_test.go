package config_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"github.com/zugzwang-io/kazu/config"
)

// These tests read kazu.schema.json the way an editor or another tool
// would: plain YAML, a generic JSON Schema validator, nothing from Kazu.

const schemaID = "https://zugzwang-io.github.io/kazu/kazu.schema.json"

func compile(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(config.Schema))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaID, doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile(schemaID)
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

func validateYAML(t *testing.T, sch *jsonschema.Schema, src []byte) error {
	t.Helper()
	var v any
	if err := yaml.Unmarshal(src, &v); err != nil {
		t.Fatal(err)
	}
	return sch.Validate(v)
}

// The documented configs are valid.
func TestSchemaAcceptsDocumentedConfigs(t *testing.T) {
	sch := compile(t)
	for _, file := range []string{"testdata/reference.yaml", "testdata/walkthrough.yaml"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateYAML(t, sch, src); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
}

const head = "system: docker-compose.yml\ntraffic: { image: grafana/k6:1.0.0 }\n"

func fault(fields string) string {
	return head + "edges: { a -> b: http }\nscenarios: { s: { faults: [ { " + fields + " } ] } }\n"
}

func check(entry string) string {
	return head + "checks: [ { " + entry + " } ]\n"
}

// Every shape the schema promises to accept, including the ones the
// documented configs don't happen to use.
func TestSchemaAccepts(t *testing.T) {
	tests := []struct{ name, yaml string }{
		{"system as manifests", "system: { manifests: ./k8s/rendered }\ntraffic: { image: x }\n"},
		{"environment as a list", head + "scenarios: { s: { traffic: { environment: [FLOW=browse, RATE=50, EMPTY=] } } }\n"},
		{"environment scalars", head + "scenarios: { s: { env: { traffic: { RATE: 50, DEBUG: true, FLOW: browse } } } }\n"},
		{"empty scenario", head + "scenarios: { baseline: }\n"},
		{"empty scenario map", head + "scenarios: { baseline: {} }\n"},
		{"scenario names with dots, underscores and dashes", head + "scenarios: { v1.2_rc-3: {} }\n"},
		{"edge without spaces", head + "edges: { checkout->payments: http }\n"},
		{"edge with tls", head + "edges: { a -> b: { protocol: grpc, tls: { ca_cert: ./ca.pem, ca_key: '${env:KEY}' } } }\n"},
		{"suite of auto scenarios", head + "suites: { pr: [auto] }\n"},
		{"scenario checks", head + "scenarios: { s: { checks: [ { recovers: { service: a, within: 30s } }, { image: x, volumes: [./c:/c] } ] } }\n"},

		{"latency", fault("edge: a -> b, fault: latency, delay: 300ms, jitter: 50ms, after: 20s")},
		{"down on a service", fault("service: b, fault: down, after: 20s, for: 15s")},
		{"partition", fault("edge: a -> b, fault: partition, for: 20s")},
		{"reset", fault("edge: a -> b, fault: reset, rate: 2%")},
		{"bandwidth", fault("edge: a -> b, fault: bandwidth, limit: 64kbps")},
		{"errors with an http status", fault("edge: a -> b, fault: errors, rate: 10%, code: 503, after: 20s")},
		{"errors with a grpc code", fault("edge: a -> b, fault: errors, rate: 1%, code: UNAVAILABLE")},
		{"latency on requests", fault("edge: a -> b, fault: latency, delay: 300ms, direction: request")},
		{"latency on responses", fault("edge: a -> b, fault: latency, delay: 300ms, direction: response")},
		{"reset on requests", fault("edge: a -> b, fault: reset, rate: 2%, direction: request")},
		{"reset on responses", fault("service: b, fault: reset, rate: 2%, direction: response")},
		{"bandwidth on requests", fault("edge: a -> b, fault: bandwidth, limit: 64kbps, direction: request")},
		{"bandwidth on responses", fault("edge: a -> b, fault: bandwidth, limit: 64kbps, direction: response")},
		{"bandwidth both ways", fault("edge: a -> b, fault: bandwidth, limit: 64kbps, direction: both")},
		{"crash", fault("service: b, fault: crash, after_requests: 200, for: 5s")},
		{"crash without for", fault("service: b, fault: crash, after: 20s")},
		{"pause", fault("service: b, fault: pause, for: 10s")},
		{"cpu", fault("service: b, fault: cpu, load: 90%")},
		{"memory", fault("service: b, fault: memory, load: 100%")},
		{"disk_full", fault("service: b, fault: disk_full, after: 30s")},
		{"named fault", fault("name: slow-pay, edge: a -> b, fault: latency, delay: 300ms, for: 30s")},
		{"from a fault's end", fault("edge: a -> b, fault: down, from: slow-pay, after: 5s")},
		{"from a fault's start", fault("edge: a -> b, fault: down, from: { start: slow-pay }")},
		{"from the latest of several", fault("edge: a -> b, fault: down, from: [slow-pay, { start: db-down }], after: 5s")},

		{"compound durations", fault("edge: a -> b, fault: latency, delay: 1.5s, after: 1m30s, for: 2h")},
		{"fractional share", fault("edge: a -> b, fault: reset, rate: 0.5%")},
		{"bandwidth units", head + "scenarios: { s: { faults: [ { edge: a -> b, fault: bandwidth, limit: 100bps }, { edge: a -> b, fault: bandwidth, limit: 1.5mbps }, { edge: a -> b, fault: bandwidth, limit: 2gbps } ] } }\n"},
		{"tolerances over 100%", check("no_regression: { service: a, measure: p99, within: 200% }")},

		{"image check with compose keys", check("image: ghcr.io/zugzwang-io/kazu-python:1, command: [python, -m, checks], volumes: [./checks:/checks:ro], environment: { DEBUG: '1' }")},
		{"sql check", check("name: no-double-charge, sql: { on: pg, query: select order_id from charges group by order_id having count(*) > 1 }")},
		{"http check", check("http: { on: api, method: POST, path: /orders, expect: { status: 201, body: ord_ } }")},
		{"http check with default method", check("http: { on: api, path: /healthz, expect: { status: 200 } }")},
		{"recovers", check("recovers: { service: payments, within: 30s }")},
		{"slo on latency", check("slo: { service: checkout, measure: p99, max: 250ms }")},
		{"slo on error rate", check("slo: { service: checkout, measure: error_rate, max: 1% }")},
		{"metric with max", check("metric: { query: up, max: 3 }")},
		{"metric with min and max", check("metric: { query: up, min: 1, max: 3 }")},
		{"metric within base with no_data", check("metric: { query: up, within: 50%, no_data: warn }")},
		{"requires sql", check("sql: { on: pg, query: x }, requires: [ { sql: { on: pg, query: select 1 } } ]")},
		{"requires requests on an edge", check("image: x, requires: [ { requests: { edge: a -> b, min: 50 } } ]")},
		{"requires requests on a service", check("slo: { service: b, measure: p99, max: 1s }, requires: [ { requests: { service: b, min: 1 } } ]")},
		{"requires several conditions", check("sql: { on: pg, query: x }, requires: [ { sql: { on: pg, query: y } }, { requests: { edge: a->b, min: 2 } } ]")},
		{"not_exercised on a check", check("recovers: { service: b, within: 30s }, not_exercised: warn")},
	}
	sch := compile(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateYAML(t, sch, []byte(tt.yaml)); err != nil {
				t.Errorf("rejected:\n%v", err)
			}
		})
	}
}

// What the schema rejects on its own. Rules relating one key to another
// (a fault's edge must be declared, ...) are Kazu's, not the schema's.
func TestSchemaRejects(t *testing.T) {
	tests := []struct {
		name, yaml string
		at         string // the instance path the error names; "*" when v6.0.3 misplaces it
		want       string // a fragment of its message
	}{
		{"missing system", "traffic: { image: x }\n", "", "missing property 'system'"},
		{"missing traffic", "system: docker-compose.yml\n", "", "missing property 'traffic'"},
		{"empty system", "system: ''\ntraffic: { image: x }\n", "/system", "minLength: got 0, want 1"},
		{"system as an empty map", "system: {}\ntraffic: { image: x }\n", "/system", "missing property 'manifests'"},
		{"system as a number", "system: 5\ntraffic: { image: x }\n", "/system", "got number, want string or object"},
		{"unknown top-level key", head + "scenarioz: {}\n", "", "additional properties 'scenarioz' not allowed"},
		{"traffic without an image", "system: x\ntraffic: { command: [run] }\n", "/traffic", "missing property 'image'"},
		{"command as a string", head + "scenarios: { a: { traffic: { command: run /x.js } } }\n", "/scenarios/a/traffic/command", "want array"},
		{"command with a number", head + "scenarios: { a: { traffic: { command: [run, 5] } } }\n", "/scenarios/a/traffic/command/1", "want string"},
		{"environment list entry without =", head + "scenarios: { a: { traffic: { environment: [FLOW] } } }\n", "/scenarios/a/traffic/environment/0", "does not match pattern"},
		{"environment value as a list", head + "scenarios: { a: { traffic: { environment: { FLOW: [a] } } } }\n", "/scenarios/a/traffic/environment/FLOW", "got array, want boolean or number or string"},
		// Not a location: v6.0.3 reports propertyNames errors at a
		// location that can belong to a sibling key.
		{"edge name without an arrow", head + "edges: { checkout payments: tcp }\n", "*", "invalid propertyName 'checkout payments'"},
		{"scenario name with a space", head + "scenarios: { bad name: {} }\n", "*", "invalid propertyName 'bad name'"},
		{"scenario name starting with a dash", head + "scenarios: { -a: {} }\n", "*", "invalid propertyName '-a'"},
		{"unknown protocol", head + "edges: { a -> b: udp }\n", "/edges/a -> b", "value must be one of 'tcp', 'http', 'grpc'"},
		{"tls without a key", head + "edges: { a -> b: { protocol: http, tls: { ca_cert: x } } }\n", "/edges/a -> b/tls", "missing property 'ca_key'"},
		{"scenario duration: the traffic decides how long it runs", head + "scenarios: { s: { duration: 180s } }\n", "/scenarios/s", "additional properties 'duration' not allowed"},
		{"telemetry, not in the schema yet", head + "telemetry: { collector: otel }\n", "", "additional properties 'telemetry' not allowed"},
		{"auto_scenarios, not in the schema yet", head + "auto_scenarios: true\n", "", "additional properties 'auto_scenarios' not allowed"},
		{"defaults, not in the schema yet", head + "defaults: { off: [latency] }\n", "", "additional properties 'defaults' not allowed"},
		{"gate, not in the schema yet", head + "gate: { trials: 3 }\n", "", "additional properties 'gate' not allowed"},

		{"fault without a kind", fault("edge: a -> b, after: 20s"), "/scenarios/s/faults/0", "missing property 'fault'"},
		{"unknown fault kind", fault("edge: a -> b, fault: slow"), "/scenarios/s/faults/0/fault", "value must be one of 'latency', 'down'"},
		{"fault without a target", fault("fault: down, after: 20s"), "/scenarios/s/faults/0", "'oneOf' failed"},
		{"fault with both targets", fault("edge: a -> b, service: b, fault: down"), "/scenarios/s/faults/0", "'oneOf' failed"},
		{"both triggers", fault("edge: a -> b, fault: down, after: 20s, after_requests: 10"), "/scenarios/s/faults/0", "'not' failed"},
		{"latency without delay", fault("edge: a -> b, fault: latency"), "/scenarios/s/faults/0", "missing property 'delay'"},
		{"reset without rate", fault("edge: a -> b, fault: reset"), "/scenarios/s/faults/0", "missing property 'rate'"},
		{"errors without rate", fault("edge: a -> b, fault: errors, code: 503"), "/scenarios/s/faults/0", "missing property 'rate'"},
		{"errors without code", fault("edge: a -> b, fault: errors, rate: 1%"), "/scenarios/s/faults/0", "missing property 'code'"},
		{"bandwidth without limit", fault("edge: a -> b, fault: bandwidth"), "/scenarios/s/faults/0", "missing property 'limit'"},
		{"cpu without load", fault("service: b, fault: cpu"), "/scenarios/s/faults/0", "missing property 'load'"},
		{"memory without load", fault("service: b, fault: memory"), "/scenarios/s/faults/0", "missing property 'load'"},
		{"a field from another kind", fault("edge: a -> b, fault: down, delay: 300ms"), "/scenarios/s/faults/0/delay", "false schema"},
		{"rate on latency", fault("edge: a -> b, fault: latency, delay: 300ms, rate: 50%"), "/scenarios/s/faults/0/rate", "false schema"},
		{"restart_after, now for", fault("service: b, fault: crash, restart_after: 5s"), "/scenarios/s/faults/0", "additional properties 'restart_after' not allowed"},
		{"errors on a service", fault("service: b, fault: errors, rate: 1%, code: 503"), "/scenarios/s/faults/0/service", "false schema"},
		{"crash on an edge", fault("edge: a -> b, fault: crash, for: 5s"), "/scenarios/s/faults/0/edge", "false schema"},
		{"cpu on an edge", fault("edge: a -> b, fault: cpu, load: 90%"), "/scenarios/s/faults/0/edge", "false schema"},
		{"blackhole, now partition", fault("edge: a -> b, fault: blackhole"), "/scenarios/s/faults/0/fault", "value must be one of 'latency', 'down', 'partition'"},
		{"timeout, dropped", fault("edge: a -> b, fault: timeout, rate: 5%"), "/scenarios/s/faults/0/fault", "value must be one of 'latency', 'down', 'partition'"},
		{"latency both ways", fault("edge: a -> b, fault: latency, delay: 300ms, direction: both"), "/scenarios/s/faults/0/direction", "value must be one of 'request', 'response'"},
		{"reset both ways", fault("edge: a -> b, fault: reset, rate: 2%, direction: both"), "/scenarios/s/faults/0/direction", "value must be one of 'request', 'response'"},
		{"bandwidth in an unknown direction", fault("edge: a -> b, fault: bandwidth, limit: 64kbps, direction: upstream"), "/scenarios/s/faults/0/direction", "value must be one of 'request', 'response', 'both'"},
		{"direction on partition", fault("edge: a -> b, fault: partition, direction: request"), "/scenarios/s/faults/0/direction", "false schema"},
		{"direction on down", fault("edge: a -> b, fault: down, direction: response"), "/scenarios/s/faults/0/direction", "false schema"},
		{"direction on errors", fault("edge: a -> b, fault: errors, rate: 1%, code: 503, direction: response"), "/scenarios/s/faults/0/direction", "false schema"},
		{"direction on crash", fault("service: b, fault: crash, direction: request"), "/scenarios/s/faults/0/direction", "false schema"},
		{"direction on pause", fault("service: b, fault: pause, direction: request"), "/scenarios/s/faults/0/direction", "false schema"},
		{"direction on cpu", fault("service: b, fault: cpu, load: 50%, direction: request"), "/scenarios/s/faults/0/direction", "false schema"},
		{"unknown fault key", fault("edge: a -> b, fault: down, retries: 3"), "/scenarios/s/faults/0", "additional properties 'retries' not allowed"},
		{"fault name with a space", fault("name: slow pay, edge: a -> b, fault: down"), "/scenarios/s/faults/0/name", "does not match pattern"},
		{"from with after_requests", fault("edge: a -> b, fault: down, from: x, after_requests: 10"), "/scenarios/s/faults/0/after_requests", "false schema"},
		{"from as an empty list", fault("edge: a -> b, fault: down, from: []"), "/scenarios/s/faults/0/from", "minItems"},
		{"from naming the same anchor twice", fault("edge: a -> b, fault: down, from: [x, x]"), "/scenarios/s/faults/0/from", "are equal"},
		{"from a fault's end, spelled out", fault("edge: a -> b, fault: down, from: { end: x }"), "/scenarios/s/faults/0/from", "missing property 'start'"},
		{"from a name with a space", fault("edge: a -> b, fault: down, from: slow pay"), "/scenarios/s/faults/0/from", "does not match pattern"},
		{"from as a number", fault("edge: a -> b, fault: down, from: 5"), "/scenarios/s/faults/0/from", "got number, want string or array or object"},

		{"duration without a unit", fault("edge: a -> b, fault: down, after: 20"), "/scenarios/s/faults/0/after", "want string"},
		{"duration as quoted number", fault("edge: a -> b, fault: down, after: '20'"), "/scenarios/s/faults/0/after", "does not match pattern"},
		{"duration with a space", fault("edge: a -> b, fault: down, after: 1m 30s"), "/scenarios/s/faults/0/after", "does not match pattern"},
		{"negative duration", fault("edge: a -> b, fault: down, after: -5s"), "/scenarios/s/faults/0/after", "does not match pattern"},
		{"duration in microseconds", fault("edge: a -> b, fault: latency, delay: 5us"), "/scenarios/s/faults/0/delay", "does not match pattern"},
		{"rate without %", fault("edge: a -> b, fault: reset, rate: 0.1"), "/scenarios/s/faults/0/rate", "want string"},
		{"rate over 100%", fault("edge: a -> b, fault: reset, rate: 150%"), "/scenarios/s/faults/0/rate", "does not match pattern"},
		{"load over 100%", fault("service: b, fault: cpu, load: 900%"), "/scenarios/s/faults/0/load", "does not match pattern"},
		{"rate as pct", fault("edge: a -> b, fault: reset, rate: 20pct"), "/scenarios/s/faults/0/rate", "does not match pattern"},
		{"bandwidth without a unit", fault("edge: a -> b, fault: bandwidth, limit: 64"), "/scenarios/s/faults/0/limit", "want string"},
		{"bandwidth in bytes", fault("edge: a -> b, fault: bandwidth, limit: 64kb"), "/scenarios/s/faults/0/limit", "does not match pattern"},
		{"bandwidth with a capital", fault("edge: a -> b, fault: bandwidth, limit: 64Kbps"), "/scenarios/s/faults/0/limit", "does not match pattern"},
		{"empty grpc code", fault("edge: a -> b, fault: errors, rate: 1%, code: ''"), "/scenarios/s/faults/0/code", "minLength"},
		{"zero request count", fault("edge: a -> b, fault: down, after_requests: 0"), "/scenarios/s/faults/0/after_requests", "minimum"},
		{"request count as text", fault("edge: a -> b, fault: down, after_requests: '200'"), "/scenarios/s/faults/0/after_requests", "want integer"},

		{"check with nothing in it", check(""), "/checks/0", "'oneOf' failed"},
		{"check with only a name", check("name: x"), "/checks/0", "'oneOf' failed"},
		{"check with two kinds", check("sql: { on: pg, query: x }, slo: { service: a, measure: p99, max: 1s }"), "/checks/0", "'oneOf' failed"},
		{"volumes without an image", check("volumes: [./checks:/checks:ro]"), "/checks/0", "'image'"},
		{"command without an image", check("sql: { on: pg, query: x }, command: [x]"), "/checks/0", "'image'"},
		{"check with an unknown key", check("sql: { on: pg, query: x }, retries: 3"), "/checks/0", "additional properties 'retries' not allowed"},
		{"check name with a space", check("name: no double charge, sql: { on: pg, query: x }"), "/checks/0/name", "does not match pattern"},
		{"sql without a query", check("sql: { on: pg }"), "/checks/0/sql", "missing property 'query'"},
		{"sql with expect", check("sql: { on: pg, query: x, expect: empty }"), "/checks/0/sql", "additional properties 'expect' not allowed"},
		{"http without on", check("http: { path: /x, expect: { status: 200 } }"), "/checks/0/http", "missing property 'on'"},
		{"http path without a slash", check("http: { on: api, path: x, expect: { status: 200 } }"), "/checks/0/http/path", "does not match pattern"},
		{"http with an unknown method", check("http: { on: api, method: OPTIONS, path: /x, expect: { status: 200 } }"), "/checks/0/http/method", "value must be one of 'GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE'"},
		{"http expecting nothing", check("http: { on: api, path: /x, expect: {} }"), "/checks/0/http/expect", "minProperties"},
		{"http status out of range", check("http: { on: api, path: /x, expect: { status: 600 } }"), "/checks/0/http/expect/status", "maximum"},
		{"unknown measure", check("no_regression: { service: a, measure: p100, within: 1% }"), "/checks/0/no_regression/measure", "value must be one of 'p50', 'p90', 'p95', 'p99', 'error_rate'"},
		{"slo max as a word", check("slo: { service: a, measure: p99, max: fast }"), "/checks/0/slo/max", "does not match pattern"},
		{"slo latency as a percent", check("slo: { service: a, measure: p99, max: 1% }"), "/checks/0/slo/max", "does not match pattern"},
		{"slo error rate as a duration", check("slo: { service: a, measure: error_rate, max: 250ms }"), "/checks/0/slo/max", "does not match pattern"},
		{"metric without a query", check("metric: { max: 3 }"), "/checks/0/metric", "missing property 'query'"},
		{"metric without a bound", check("metric: { query: up }"), "/checks/0/metric", "'anyOf' failed"},
		{"metric with within and max", check("metric: { query: up, within: 5%, max: 3 }"), "/checks/0/metric/max", "false schema"},
		{"metric max as text", check("metric: { query: up, max: '3' }"), "/checks/0/metric/max", "want number"},
		{"metric within in points", check("metric: { query: up, within: 1pp }"), "/checks/0/metric/within", "does not match pattern"},
		{"unknown severity", check("metric: { query: up, max: 3, no_data: ignore }"), "/checks/0/metric/no_data", "value must be one of 'fail', 'warn'"},
		{"empty requires", check("image: x, requires: []"), "/checks/0/requires", "minItems"},
		{"requires as a map", check("image: x, requires: { sql: { on: pg, query: x } }"), "/checks/0/requires", "want array"},
		{"requirement with both kinds", check("image: x, requires: [ { sql: { on: pg, query: x }, requests: { service: b, min: 1 } } ]"), "/checks/0/requires/0", "'oneOf' failed"},
		{"requirement with neither kind", check("image: x, requires: [ {} ]"), "/checks/0/requires/0", "'oneOf' failed"},
		{"requirement with an unknown kind", check("image: x, requires: [ { metric: { query: up } } ]"), "/checks/0/requires/0", "additional properties 'metric' not allowed"},
		{"requires sql without on", check("image: x, requires: [ { sql: { query: x } } ]"), "/checks/0/requires/0/sql", "missing property 'on'"},
		{"requires sql with an unknown key", check("image: x, requires: [ { sql: { on: pg, query: x, rows: 1 } } ]"), "/checks/0/requires/0/sql", "additional properties 'rows' not allowed"},
		{"requests without min", check("image: x, requires: [ { requests: { service: b } } ]"), "/checks/0/requires/0/requests", "missing property 'min'"},
		{"requests with min 0", check("image: x, requires: [ { requests: { service: b, min: 0 } } ]"), "/checks/0/requires/0/requests/min", "minimum"},
		{"requests with min as text", check("image: x, requires: [ { requests: { service: b, min: '5' } } ]"), "/checks/0/requires/0/requests/min", "want integer"},
		{"requests with edge and service", check("image: x, requires: [ { requests: { edge: a -> b, service: b, min: 1 } } ]"), "/checks/0/requires/0/requests", "'oneOf' failed"},
		{"requests with neither edge nor service", check("image: x, requires: [ { requests: { min: 1 } } ]"), "/checks/0/requires/0/requests", "'oneOf' failed"},
		{"requests with an unknown key", check("image: x, requires: [ { requests: { service: b, min: 1, max: 5 } } ]"), "/checks/0/requires/0/requests", "additional properties 'max' not allowed"},
		{"requests on an edge without an arrow", check("image: x, requires: [ { requests: { edge: a b, min: 1 } } ]"), "/checks/0/requires/0/requests/edge", "does not match pattern"},
		{"check severity other than fail or warn", check("image: x, not_exercised: ignore"), "/checks/0/not_exercised", "value must be one of 'fail', 'warn'"},
		{"sql check with an empty query", check("sql: { on: pg, query: '' }"), "/checks/0/sql/query", "minLength"},
		{"sql check with a blank query", check("sql: { on: pg, query: '  ' }"), "/checks/0/sql/query", "does not match pattern"},
		{"requires sql with an empty query", check("image: x, requires: [ { sql: { on: pg, query: '' } } ]"), "/checks/0/requires/0/sql/query", "minLength"},
		{"requires sql with a blank query", check("image: x, requires: [ { sql: { on: pg, query: \"\\t \" } } ]"), "/checks/0/requires/0/sql/query", "does not match pattern"},
		{"requests on a service name with a space", check("image: x, requires: [ { requests: { service: 'a b', min: 1 } } ]"), "/checks/0/requires/0/requests/service", "does not match pattern"},
		{"requires on its own", check("requires: [ { requests: { service: b, min: 1 } } ]"), "/checks/0", "'oneOf' failed"},
		{"scenario check with two kinds", head + "scenarios: { s: { checks: [ { image: x, sql: { on: pg, query: x } } ] } }\n", "/scenarios/s/checks/0", "'oneOf' failed"},

		{"empty suite", head + "suites: { pr: [] }\n", "/suites/pr", "minItems"},
		{"suite as a word other than all", head + "suites: { pr: everything }\n", "/suites/pr", "value must be 'all'"},
	}
	sch := compile(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.want == "" {
				t.Fatal("no message to check: an unrelated error would pass")
			}
			err := validateYAML(t, sch, []byte(tt.yaml))
			if err == nil {
				t.Fatal("accepted")
			}
			msg := err.Error()
			if tt.at != "*" && !strings.Contains(msg, "at '"+tt.at+"':") {
				t.Errorf("no error at %q in:\n%v", tt.at, err)
			}
			if !strings.Contains(msg, tt.want) {
				t.Errorf("no error saying %q in:\n%v", tt.want, err)
			}
		})
	}
}

// reference.yaml shows every lever the schema offers, and unshown lists, by
// reason, what it can't carry alongside the form it uses. A lever key is a
// path (a.b, * for any name, [] for an array item, restarting at each $defs
// entry's name, and [prop=value] for what a then adds when its if holds),
// then #type for a type alternative or =value for an enum or const value.
func TestReferenceShowsEveryLever(t *testing.T) {
	unshown := map[string][]string{
		"manifests replace the compose file; shown commented out":       {"system#object", "system.manifests"},
		"within can't be combined with min or max; shown commented out": {"check.metric.within"},
		"a method only changes the verb sent; POST shows the key": {
			"check.http.method=GET", "check.http.method=HEAD", "check.http.method=PUT",
			"check.http.method=PATCH", "check.http.method=DELETE",
		},
		"a latency percentile, written like p99":                                 {"measure=p50", "measure=p90", "measure=p95"},
		"one direction, like request; a third bandwidth fault would add nothing": {"fault[fault=bandwidth].direction=response"},
	}
	excused := map[string]bool{}
	for _, keys := range unshown {
		for _, k := range keys {
			excused[k] = true
		}
	}

	var root map[string]any
	if err := json.Unmarshal(config.Schema, &root); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("testdata/reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	l := newLevers(root["$defs"].(map[string]any))
	l.offer(root, "")
	l.show(root, doc, "")

	for _, problem := range slices.Sorted(maps.Keys(l.unknown)) {
		t.Errorf("the lever walk can't read %s; teach it what that offers", problem)
	}
	for _, key := range slices.Sorted(maps.Keys(l.offered)) {
		switch {
		case !l.shown[key] && !excused[key]:
			t.Errorf("reference.yaml doesn't show %s", key)
		case l.shown[key] && excused[key]:
			t.Errorf("reference.yaml shows %s; drop it from unshown", key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(excused)) {
		if !l.offered[key] {
			t.Errorf("unshown lists %s, which the schema doesn't offer", key)
		}
	}
}

// levers collects lever keys: offered by the schema, shown by a document.
// unknown collects what the walk can't account for (a keyword, a $ref, a
// loop), each with its path, so a schema that outgrows the walk fails
// rather than offering less. expanded holds the $defs entries offer has
// walked; each is walked once.
type levers struct {
	defs                    map[string]any
	offered, shown, unknown map[string]bool
	expanded                map[string]bool
}

func newLevers(defs map[string]any) *levers {
	return &levers{defs: defs, offered: map[string]bool{}, shown: map[string]bool{}, unknown: map[string]bool{}, expanded: map[string]bool{}}
}

// keywords are the schema keywords the walk understands.
var keywords = map[string]bool{
	"$ref": true, "enum": true, "const": true, "type": true, "properties": true,
	"additionalProperties": true, "items": true, "if": true, "then": true, "else": true,
	"allOf": true, "oneOf": true, "anyOf": true, "dependentSchemas": true, "propertyNames": true,
	"$schema": true, "$id": true, "$defs": true, "title": true, "description": true,
	"not": true, "required": true, "dependentRequired": true,
	"pattern": true, "minLength": true, "minimum": true, "maximum": true,
	"minItems": true, "uniqueItems": true, "minProperties": true,
}

// anything stands for every value: views for it take every branch.
type anything struct{}

// view is a subschema that applies to a value, with the path its keys
// take.
type view struct {
	s    map[string]any
	path string
}

// views flattens schema into the subschemas that apply to v at path: the
// schema, its $defs entry (from the entry's name), and its branches.
// propertyNames is read only to check it offers no values.
func (l *levers) views(schema any, path string, v any) []view {
	_, offering := v.(anything)
	var vs []view
	chain := map[string]bool{}
	var walk func(schema any, path string, names bool)
	walk = func(schema any, path string, names bool) {
		s, ok := schema.(map[string]any)
		if !ok {
			return
		}
		for kw := range s {
			if !keywords[kw] {
				l.unknown[path+": keyword "+kw] = true
			}
		}
		if !names {
			vs = append(vs, view{s, path})
		} else if len(values(s)) > 0 {
			l.unknown[path+": values for property names"] = true
		}
		if ref, ok := s["$ref"].(string); ok {
			name := strings.TrimPrefix(ref, "#/$defs/")
			d, ok := l.defs[name]
			switch {
			case !ok:
				l.unknown[path+": $ref "+ref] = true
			case chain[name]:
				l.unknown[path+": $ref "+ref+" loops"] = true
			case offering && !names && l.expanded[name]:
			default:
				if offering && !names {
					l.expanded[name] = true
				}
				chain[name] = true
				walk(d, name, names)
				delete(chain, name)
			}
		}
		if pn, ok := s["propertyNames"]; ok {
			walk(pn, path, true)
		}
		for _, b := range branches(s, path, v) {
			walk(b.s, b.path, names)
		}
	}
	walk(schema, path, false)
	return vs
}

// branch is a subschema that applies at its parent's place, with the path
// its keys take.
type branch struct {
	s    any
	path string
}

// branches are the subschemas that apply to v alongside s: every allOf,
// oneOf, anyOf and dependentSchemas entry, and then or else. When if tests
// a property's values, then applies to a v holding one of them and keys
// its levers by that value; else applies otherwise. Any other if takes both.
func branches(s map[string]any, path string, v any) []branch {
	var bs []branch
	prop, vals := condition(s["if"])
	if prop == "" {
		bs = append(bs, branch{s["then"], path}, branch{s["else"], path})
	} else {
		m, _ := v.(map[string]any)
		_, all := v.(anything)
		held := false
		for _, val := range vals {
			if all || (m != nil && fmt.Sprint(m[prop]) == fmt.Sprint(val)) {
				held = !all
				bs = append(bs, branch{s["then"], fmt.Sprintf("%s[%s=%v]", path, prop, val)})
			}
		}
		if !held {
			bs = append(bs, branch{s["else"], path})
		}
	}
	for _, kw := range []string{"allOf", "oneOf", "anyOf"} {
		list, _ := s[kw].([]any)
		for _, b := range list {
			bs = append(bs, branch{b, path})
		}
	}
	deps, _ := s["dependentSchemas"].(map[string]any)
	for _, b := range deps {
		bs = append(bs, branch{b, path})
	}
	return bs
}

// condition returns the property an if tests and the values it accepts, or
// "" unless the if is exactly that: one required property whose schema only
// lists values. An if with more to it could fail where this says it holds,
// and over-show a lever.
func condition(ifSchema any) (string, []any) {
	s, _ := ifSchema.(map[string]any)
	props, _ := s["properties"].(map[string]any)
	required, _ := s["required"].([]any)
	if len(s) != 2 || len(props) != 1 || len(required) != 1 {
		return "", nil
	}
	prop, _ := required[0].(string)
	ps, _ := props[prop].(map[string]any)
	if len(ps) != 1 || len(values(ps)) == 0 {
		return "", nil
	}
	return prop, values(ps)
}

// values are the enum and const values a schema allows.
func values(s map[string]any) []any {
	vs, _ := s["enum"].([]any)
	if c, ok := s["const"]; ok {
		vs = append(vs, c)
	}
	return vs
}

// sub returns the subschema s gives key: its property, or else
// additionalProperties, and the path segment for it. A false subschema
// allows nothing, so it offers nothing.
func sub(s map[string]any, key string) (any, string, bool) {
	props, _ := s["properties"].(map[string]any)
	if p, ok := props[key]; ok {
		return p, key, p != false
	}
	ap, ok := s["additionalProperties"]
	return ap, "*", ok && ap != false
}

// offer adds every key the schema offers at path.
func (l *levers) offer(schema any, path string) {
	for _, vw := range l.views(schema, path, anything{}) {
		for _, v := range values(vw.s) {
			l.offered[valueKey(vw.path, v)] = true
		}
		types, _ := vw.s["type"].([]any)
		for _, typ := range types {
			l.offered[typeKey(vw.path, typ)] = true
		}
		props, _ := vw.s["properties"].(map[string]any)
		keys := slices.Collect(maps.Keys(props))
		if _, ok := vw.s["additionalProperties"]; ok {
			keys = append(keys, "*")
		}
		for _, k := range keys {
			if s, seg, ok := sub(vw.s, k); ok {
				l.offered[join(vw.path, seg)] = true
				l.offer(s, join(vw.path, seg))
			}
		}
		l.offer(vw.s["items"], vw.path+"[]")
	}
}

// show adds the keys value v exercises under schema at path.
func (l *levers) show(schema, v any, path string) {
	for _, vw := range l.views(schema, path, v) {
		for _, typ := range jsonTypes(v) {
			l.shown[typeKey(vw.path, typ)] = true
		}
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if s, seg, ok := sub(vw.s, k); ok {
					l.shown[join(vw.path, seg)] = true
					l.show(s, child, join(vw.path, seg))
				}
			}
		case []any:
			for _, item := range v {
				l.show(vw.s["items"], item, vw.path+"[]")
			}
		default:
			l.shown[valueKey(vw.path, v)] = true
		}
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func valueKey(path string, v any) string { return fmt.Sprintf("%s=%v", path, v) }

func typeKey(path string, typ any) string { return fmt.Sprintf("%s#%v", path, typ) }

// jsonTypes names the JSON Schema types a decoded YAML value matches.
func jsonTypes(v any) []string {
	switch v.(type) {
	case nil:
		return []string{"null"}
	case bool:
		return []string{"boolean"}
	case int:
		return []string{"integer", "number"}
	case float64:
		return []string{"number"}
	case string:
		return []string{"string"}
	case []any:
		return []string{"array"}
	case map[string]any:
		return []string{"object"}
	}
	return nil
}

// Only a plain property test keys a then by value; anything more is read
// as an untested if.
func TestCondition(t *testing.T) {
	tests := []struct{ name, ifSchema, want string }{
		{"const", `{"required": ["fault"], "properties": {"fault": {"const": "reset"}}}`, "fault"},
		{"enum", `{"required": ["fault"], "properties": {"fault": {"enum": ["down", "partition"]}}}`, "fault"},
		{"not required", `{"properties": {"fault": {"const": "reset"}}}`, ""},
		{"another keyword", `{"required": ["fault"], "properties": {"fault": {"const": "reset"}}, "minProperties": 3}`, ""},
		{"another required property", `{"required": ["fault", "rate"], "properties": {"fault": {"const": "reset"}}}`, ""},
		{"required names another property", `{"required": ["rate"], "properties": {"fault": {"const": "reset"}}}`, ""},
		{"more than values", `{"required": ["fault"], "properties": {"fault": {"const": "reset", "pattern": "x"}}}`, ""},
		{"a type", `{"type": "string"}`, ""},
	}
	for _, tt := range tests {
		var s any
		if err := json.Unmarshal([]byte(tt.ifSchema), &s); err != nil {
			t.Fatal(err)
		}
		if got, _ := condition(s); got != tt.want {
			t.Errorf("%s: condition = %q, want %q", tt.name, got, tt.want)
		}
	}
}
