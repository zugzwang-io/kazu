package config_test

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/zugzwang-io/kazu/config"
)

// The documented configs load cleanly and decode to what they say.
func TestReference(t *testing.T) {
	cfg, err := config.Load("testdata/reference.yaml")
	if err != nil {
		t.Fatal(err)
	}

	if cfg.System.Compose != "docker-compose.yml" {
		t.Errorf("system = %+v", cfg.System)
	}
	wantTraffic := config.Service{
		Image:       "grafana/k6:1.0.0",
		Command:     []string{"run", "/load/traffic.js"},
		Volumes:     []string{"./load:/load:ro"},
		Environment: map[string]string{"FLOW": "checkout", "RATE": "20"},
	}
	if !reflect.DeepEqual(cfg.Traffic, wantTraffic) {
		t.Errorf("traffic = %+v", cfg.Traffic)
	}

	var edges []string
	for _, e := range cfg.Edges {
		edges = append(edges, e.Name()+" "+string(e.Protocol))
	}
	wantEdges := []string{
		"traffic -> checkout http", "checkout -> payments http", "checkout -> postgres tcp",
		"payments -> fraud grpc", "checkout -> auth http",
	}
	if !reflect.DeepEqual(edges, wantEdges) {
		t.Errorf("edges in file order = %q", edges)
	}
	if auth, _ := cfg.Edge("checkout -> auth"); auth.TLS == nil || auth.TLS.CAKey != "${env:KAZU_TEST_CA_KEY}" {
		t.Errorf("tls = %+v", auth.TLS)
	}
	if !cfg.Edges[0].UserFacing() || cfg.Edges[1].UserFacing() {
		t.Error("only edges from traffic are user-facing")
	}
	wantConns := []config.Connection{
		{Name: "postgres", URL: "postgres://postgres:dev@postgres/checkout"},
		{Name: "checkout", URL: "http://checkout:8080"},
	}
	if !reflect.DeepEqual(cfg.Connections, wantConns) {
		t.Errorf("connections = %+v", cfg.Connections)
	}
	var names []string
	for _, s := range cfg.Scenarios {
		names = append(names, s.Name)
	}
	wantNames := []string{"baseline", "slow-payments", "flaky-network", "payments-crashes", "starved-postgres", "rare-errors", "double-click"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Errorf("scenarios in file order = %q", names)
	}

	if baseline, _ := cfg.Scenario("baseline"); baseline.Faults != nil || baseline.Checks != nil {
		t.Errorf("baseline = %+v, want no faults or checks", baseline)
	}

	const pay = "checkout -> payments"
	slow, _ := cfg.Scenario("slow-payments")
	wantSlow := []config.Fault{
		{Edge: pay, Kind: config.Latency, Direction: config.ResponseDirection, Delay: 300 * time.Millisecond, Jitter: 50 * time.Millisecond, After: 20 * time.Second, For: 30 * time.Second},
		{Edge: pay, Kind: config.Errors, Rate: 10, Code: "503", After: 20 * time.Second, For: 30 * time.Second},
		{Edge: pay, Kind: config.Down, After: 30 * time.Second, For: 5 * time.Second},
		{Edge: pay, Kind: config.Latency, Direction: config.RequestDirection, Delay: 1500 * time.Millisecond, After: time.Minute, For: 20 * time.Second},
	}
	if !reflect.DeepEqual(slow.Faults, wantSlow) {
		t.Errorf("slow-payments faults = %+v", slow.Faults)
	}

	flaky, _ := cfg.Scenario("flaky-network")
	var directions []string
	for _, f := range flaky.Faults {
		directions = append(directions, string(f.Kind)+" "+string(f.Direction))
	}
	wantDirections := []string{"reset request", "reset response", "bandwidth both", "bandwidth request"}
	if !reflect.DeepEqual(directions, wantDirections) {
		t.Errorf("flaky-network directions = %q", directions)
	}
	if len(flaky.Faults) != 4 {
		t.Fatalf("flaky-network faults = %+v", flaky.Faults)
	}
	if f := flaky.Faults; f[0].Rate != 5 || f[2].Limit != 256_000 || f[3].Limit != 1_500_000 {
		t.Errorf("flaky-network faults = %+v", f)
	}

	crashes, _ := cfg.Scenario("payments-crashes")
	if f := crashes.Faults[0]; f.Name != "first-crash" || f.Service != "payments" || f.Kind != config.Crash || f.AfterRequests != 200 || f.For != 5*time.Second {
		t.Errorf("first-crash = %+v", f)
	}
	var from [][]config.Anchor
	for _, f := range crashes.Faults {
		from = append(from, f.From)
	}
	wantFrom := [][]config.Anchor{
		nil,
		{{Fault: "first-crash"}},
		{{Fault: "first-crash", Start: true}},
		{{Fault: "first-crash"}, {Fault: "second-crash", Start: true}},
	}
	if !reflect.DeepEqual(from, wantFrom) {
		t.Errorf("payments-crashes anchors = %+v", from)
	}
	if f := crashes.Faults[2]; f.Kind != config.Partition || f.Direction != "" || f.For != 10*time.Second {
		t.Errorf("partition = %+v", f)
	}
	if f := crashes.Faults[3]; f.Service != "postgres" || f.Kind != config.Down || f.After != 2*time.Second {
		t.Errorf("down = %+v", f)
	}
	if c := crashes.Checks; len(c) != 1 || c[0].Name != "recovers-5" || c[0].Recovers.Service != "payments" || c[0].Requires != nil {
		t.Errorf("payments-crashes checks = %+v, want recovers-5, numbered after the 4 top-level checks", c)
	}

	starved, _ := cfg.Scenario("starved-postgres")
	var kinds []config.FaultKind
	for _, f := range starved.Faults {
		kinds = append(kinds, f.Kind)
	}
	if !reflect.DeepEqual(kinds, []config.FaultKind{config.CPU, config.Memory, config.DiskFull, config.Pause}) || starved.Faults[0].Load != 90 || starved.Faults[1].Load != 80 {
		t.Errorf("starved-postgres faults = %+v", starved.Faults)
	}

	rare, _ := cfg.Scenario("rare-errors")
	if f := rare.Faults[0]; rare.NotExercised != config.Warn || f.Rate != 1 || f.Code != "UNAVAILABLE" || f.For != 0 {
		t.Errorf("rare-errors = %+v", rare)
	}
	wantP99 := []config.Requirement{{Kind: config.RequestsRequirement, Requests: &config.Requests{Service: "payments", Min: 200}}}
	if c := rare.Checks[0]; c.Name != "payments_p99" || *c.NoRegression != (config.NoRegression{Service: "payments", Measure: config.P99, Within: 10}) || c.NotExercised != config.Fail || !reflect.DeepEqual(c.Requires, wantP99) {
		t.Errorf("payments_p99 = %+v, requires %+v", c, c.Requires)
	}

	double, _ := cfg.Scenario("double-click")
	if double.Faults != nil || double.Traffic == nil || !reflect.DeepEqual(double.Traffic.Command, []string{"run", "/load/double-click.js"}) || double.Traffic.Volumes != nil {
		t.Errorf("double-click = %+v, traffic %+v", double, double.Traffic)
	}
	wantEnv := []config.ServiceEnv{
		{Service: "traffic", Vars: map[string]string{"DURATION": "180s"}},
		{Service: "payments", Vars: map[string]string{"LOG_CHARGES": "true"}},
	}
	if !reflect.DeepEqual(double.Env, wantEnv) {
		t.Errorf("double-click env = %+v", double.Env)
	}
	charged := double.Checks[0]
	wantCharged := []config.Requirement{
		{Kind: config.SQLRequirement, SQL: &config.SQL{On: "postgres", Query: "select 1 from charges limit 1"}},
		{Kind: config.RequestsRequirement, Requests: &config.Requests{Edge: pay, Min: 50}},
	}
	if charged.Name != "charged_once" || charged.SQL == nil || !strings.HasPrefix(charged.SQL.Query, "select order_id") || !reflect.DeepEqual(charged.Requires, wantCharged) {
		t.Errorf("charged_once = %+v, requires %+v", charged, charged.Requires)
	}

	var checks []string
	for _, c := range cfg.Checks {
		checks = append(checks, c.Name)
	}
	wantChecks := []string{"invariants", "keyless_order_rejected", "slo-3", "pool_size"}
	if !reflect.DeepEqual(checks, wantChecks) {
		t.Errorf("check names = %q", checks)
	}
	wantImage := &config.Service{
		Image:       "ghcr.io/zugzwang-io/kazu-python:1",
		Command:     []string{"python", "-m", "checks"},
		Volumes:     []string{"./checks:/checks:ro"},
		Environment: map[string]string{"CHECKS_DB": "postgres://postgres:dev@postgres/checkout"},
	}
	if !reflect.DeepEqual(cfg.Checks[0].Image, wantImage) {
		t.Errorf("image check = %+v", cfg.Checks[0].Image)
	}
	wantHTTP := config.HTTPRequest{On: "checkout", Method: "POST", Path: "/orders", ExpectStatus: 400, ExpectBody: "Idempotency-Key"}
	if h := cfg.Checks[1].HTTP; h == nil || *h != wantHTTP {
		t.Errorf("http check = %+v", h)
	}
	if slo := cfg.Checks[2].SLO; *slo != (config.SLO{Service: "checkout", Measure: config.ErrorRate, MaxRate: 1}) {
		t.Errorf("slo = %+v", slo)
	}
	if m := cfg.Checks[3].Metric; m.Min == nil || *m.Min != 1 || m.Max == nil || *m.Max != 20 || m.Within != nil || m.NoData != config.Warn {
		t.Errorf("metric = %+v", m)
	}

	wantSuites := []config.Suite{
		{Name: "pr", Scenarios: []string{"baseline", "slow-payments", "double-click"}},
		{Name: "release", All: true},
	}
	if !reflect.DeepEqual(cfg.Suites, wantSuites) {
		t.Errorf("suites = %+v", cfg.Suites)
	}
}

// Each commented-out line in reference.yaml (code, then its own trailing
// comment) is an alternative the file can't hold alongside what it uses: put
// back, the file no longer loads, and a line marked rejected is the one
// reported.
func TestReferenceAlternativesDontLoad(t *testing.T) {
	src, err := os.ReadFile("testdata/reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	commented := regexp.MustCompile(`^(\s*)# (\S.*?)\s+# (.*)$`)
	found := 0
	for i, line := range lines {
		m := commented.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		found++
		restored := slices.Clone(lines)
		restored[i] = m[1] + m[2]
		_, err := config.Parse("reference.yaml", []byte(strings.Join(restored, "\n")))
		switch {
		case err == nil:
			t.Errorf("line %d, put back, still loads: %s", i+1, m[2])
		case strings.HasPrefix(m[3], "rejected:") && !strings.Contains(err.Error(), fmt.Sprintf("reference.yaml:%d:", i+1)):
			t.Errorf("line %d, put back, isn't the line reported:\n%v", i+1, err)
		}
	}
	if found != 5 {
		t.Errorf("found %d commented-out lines, want 5", found)
	}
}

func TestWalkthrough(t *testing.T) {
	cfg, err := config.Load("testdata/walkthrough.yaml")
	if err != nil {
		t.Fatal(err)
	}
	stripe, _ := cfg.Scenario("stripe-errors")
	if f := stripe.Faults[0]; f.Kind != config.Errors || f.Code != "503" || f.Rate != 10 {
		t.Errorf("stripe-errors fault = %+v", f)
	}
	if img := cfg.Checks[0].Image; img == nil || img.Image != "ghcr.io/zugzwang-io/kazu-python:1" {
		t.Errorf("image check = %+v", img)
	}
	if m := cfg.Checks[1].Metric; m.Max == nil || *m.Max != 3 || m.Within != nil {
		t.Errorf("metric = %+v", m)
	}
}

// base declares a small system; cases append to it, so line 10 is the
// first line of a case.
const base = `system: docker-compose.yml
traffic: { image: grafana/k6:1.0.0 }
edges:
  traffic -> checkout: http
  checkout -> payments: http
  checkout -> postgres: tcp
  payments -> postgres: tcp
connections:
  postgres: postgres://postgres:dev@postgres/shop
`

func parse(t *testing.T, tail string) *config.Config {
	t.Helper()
	cfg, err := config.Parse("kazu.yaml", []byte(base+tail))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func firstFault(t *testing.T, fields string) config.Fault {
	t.Helper()
	cfg := parse(t, "scenarios: { a: { faults: [ { "+fields+" } ] } }\n")
	return cfg.Scenarios[0].Faults[0]
}

// Every string format decodes to the value it names.
func TestFormats(t *testing.T) {
	durations := map[string]time.Duration{"300ms": 300 * time.Millisecond, "1.5s": 1500 * time.Millisecond, "1m30s": 90 * time.Second, "2h": 2 * time.Hour}
	for text, want := range durations {
		if got := firstFault(t, "edge: checkout -> payments, fault: latency, delay: "+text).Delay; got != want {
			t.Errorf("delay %s = %v, want %v", text, got, want)
		}
	}
	rates := map[string]config.Percent{"2%": 2, "0.5%": 0.5, "100%": 100}
	for text, want := range rates {
		if got := firstFault(t, "edge: checkout -> payments, fault: reset, rate: "+text).Rate; got != want {
			t.Errorf("rate %s = %v, want %v", text, got, want)
		}
	}
	limits := map[string]config.BitRate{"100bps": 100, "64kbps": 64_000, "1.5mbps": 1_500_000, "2gbps": 2_000_000_000}
	for text, want := range limits {
		if got := firstFault(t, "edge: checkout -> payments, fault: bandwidth, limit: "+text).Limit; got != want {
			t.Errorf("limit %s = %v, want %v", text, got, want)
		}
	}
	if f := firstFault(t, "service: payments, fault: cpu, load: 90%"); f.Load != 90 {
		t.Errorf("load = %v", f.Load)
	}
	cfg := parse(t, "checks: [ { no_regression: { service: payments, measure: p99, within: 150% } } ]\n")
	if w := cfg.Checks[0].NoRegression.Within; w != 150 {
		t.Errorf("within 150%% = %v", w)
	}
	cfg = parse(t, "checks: [ { slo: { service: payments, measure: error_rate, max: 1% } }, { metric: { query: up, within: 50% } } ]\n")
	if slo := cfg.Checks[0].SLO; slo.MaxRate != 1 || slo.MaxLatency != 0 {
		t.Errorf("slo error_rate max 1%% = %+v", slo)
	}
	if w := cfg.Checks[1].Metric.Within; w == nil || *w != 50 {
		t.Errorf("metric within 50%% = %v", w)
	}
}

// Kinds that take a direction get the written one or their default; every
// other kind has none.
func TestFaultDirection(t *testing.T) {
	tests := []struct {
		fields string
		want   config.Direction
	}{
		{"edge: checkout -> payments, fault: latency, delay: 1s", config.ResponseDirection},
		{"edge: checkout -> payments, fault: latency, delay: 1s, direction: request", config.RequestDirection},
		{"edge: checkout -> payments, fault: latency, delay: 1s, direction: response", config.ResponseDirection},
		{"edge: checkout -> payments, fault: reset, rate: 5%", config.RequestDirection},
		{"edge: checkout -> payments, fault: reset, rate: 5%, direction: response", config.ResponseDirection},
		{"service: payments, fault: reset, rate: 5%, direction: request", config.RequestDirection},
		{"edge: checkout -> payments, fault: bandwidth, limit: 64kbps", config.BothDirections},
		{"edge: checkout -> payments, fault: bandwidth, limit: 64kbps, direction: request", config.RequestDirection},
		{"edge: checkout -> payments, fault: bandwidth, limit: 64kbps, direction: response", config.ResponseDirection},
		{"edge: checkout -> payments, fault: partition", ""},
		{"edge: checkout -> payments, fault: down", ""},
		{"edge: checkout -> payments, fault: errors, rate: 5%, code: 503", ""},
		{"service: payments, fault: pause", ""},
	}
	for _, tt := range tests {
		if got := firstFault(t, tt.fields).Direction; got != tt.want {
			t.Errorf("%s: direction %q, want %q", tt.fields, got, tt.want)
		}
	}
}

// Numbers the schema accepts but Go can't hold, or that YAML writes in a form
// the schema can't tell from an integer, are errors rather than zeros.
func TestRejectsLossyNumbers(t *testing.T) {
	tests := []struct{ name, tail, want string }{
		{"float as a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 200.0 } ] } }\n", "expected a whole number, got 200.0"},
		{"exponent as a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 2e2 } ] } }\n", "expected a whole number, got 2e2"},
		{"oversized request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 99999999999999999999 } ] } }\n", "expected a whole number"},
		{"float as a required request count", "checks: [ { image: x, requires: [ { requests: { service: payments, min: 50.0 } } ] } ]\n", "expected a whole number, got 50.0"},
		{"hex as a required request count", "checks: [ { image: x, requires: [ { requests: { service: payments, min: 0x10 } } ] } ]\n", "kazu.yaml:10:73: write 16, not 0x10"},
		{"leading zero as a required request count", "checks: [ { image: x, requires: [ { requests: { service: payments, min: 010 } } ] } ]\n", "kazu.yaml:10:73: write 8, not 010"},
		{"leading zero as a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 010 } ] } }\n", "write 8, not 010"},
		{"hex as a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 0x10 } ] } }\n", "write 16, not 0x10"},
		{"octal as a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 0o10 } ] } }\n", "write 8, not 0o10"},
		{"underscores in a request count", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 1_0 } ] } }\n", "write 10, not 1_0"},
		{"leading zero as a status", "checks: [ { http: { on: postgres, path: /x, expect: { status: 0200 } } } ]\n", "write 128, not 0200"},
		{"float status", "checks: [ { http: { on: postgres, path: /x, expect: { status: 200.0 } } } ]\n", "expected a whole number, got 200.0"},
		{"duration overflow", "scenarios: { a: { faults: [ { service: payments, fault: down, after: 9999999999999h } ] } }\n", "is not a duration Kazu can hold"},
		{"percent overflow", "checks: [ { no_regression: { service: payments, measure: p99, within: 1" + strings.Repeat("0", 400) + "% } } ]\n", "is too large a number"},
		{"bandwidth overflow", "scenarios: { a: { faults: [ { edge: checkout -> payments, fault: bandwidth, limit: 99999999999gbps } ] } }\n", "is too large a bandwidth"},
		{"status past int64 is still a number to the schema", "checks: [ { http: { on: postgres, path: /x, expect: { status: 18446744073709551615 } } } ]\n", "checks[0].http.expect.status: must be at most 599"},
		{"request count past int64", "scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 18446744073709551615 } ] } }\n", "18446744073709551615 is too large a number"},
		{"infinite metric bound", "checks: [ { metric: { query: up, max: .inf } } ]\n", "kazu.yaml:10:39: .inf is not a finite number"},
		{"NaN metric bound", "checks: [ { metric: { query: up, min: .NaN } } ]\n", "kazu.yaml:10:39: .NaN is not a finite number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Parse("kazu.yaml", []byte(base+tt.tail))
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tt.want) || !strings.HasPrefix(err.Error(), "kazu.yaml:") {
				t.Errorf("error = %v, want %q with the file name", err, tt.want)
			}
		})
	}
}

// A number too large to hold is reported as that alone, not also as a
// spelling to correct.
func TestOversizedHexIsOneProblem(t *testing.T) {
	_, err := config.Parse("kazu.yaml", []byte(base+"scenarios: { a: { faults: [ { service: payments, fault: crash, after_requests: 0xFFFFFFFFFFFFFFFF } ] } }\n"))
	want := "kazu.yaml:10:80: 0xFFFFFFFFFFFFFFFF is too large a number"
	if err == nil || err.Error() != want {
		t.Errorf("got  %v\nwant %s", err, want)
	}
}

// Edge names are canonical however the file spaces them, on both sides of
// the lookup.
func TestEdgeNameSpacing(t *testing.T) {
	for _, spelling := range []string{"a -> b", "a->b", "  a  ->   b  "} {
		cfg, err := config.Parse("kazu.yaml", []byte("system: x\ntraffic: { image: x }\nedges: { '"+spelling+"': http }\nscenarios: { s: { faults: [ { edge: '"+spelling+"', fault: down } ] } }\n"))
		if err != nil {
			t.Fatalf("%q: %v", spelling, err)
		}
		if e := cfg.Edges[0]; e.Caller != "a" || e.Callee != "b" || e.Name() != "a -> b" {
			t.Errorf("%q: edge = %+v", spelling, e)
		}
		if f := cfg.Scenarios[0].Faults[0]; f.Edge != "a -> b" {
			t.Errorf("%q: fault edge = %q", spelling, f.Edge)
		}
		if _, ok := cfg.Edge(cfg.Scenarios[0].Faults[0].Edge); !ok {
			t.Errorf("%q: fault's edge does not resolve", spelling)
		}
	}
}

func TestChecks(t *testing.T) {
	cfg, err := config.Parse("kazu.yaml", []byte(`system: docker-compose.yml
traffic: { image: grafana/k6:1.0.0 }
edges: { traffic -> checkout: http, checkout -> postgres: tcp }
connections: { postgres: postgres://postgres:dev@postgres/shop, api: http://checkout:8080 }
checks:
  - http: { on: api, method: POST, path: /orders, expect: { status: 201, body: ord_ } }
  - http: { on: api, path: /healthz, expect: { status: 200 } }
  - { name: settled, sql: { on: postgres, query: "select id from orders where status = 'pending'" } }
  - sql: { on: postgres, query: select 2 }
  - slo: { service: checkout, measure: p99, max: 250ms }
  - metric: { query: up, min: 1, max: 3, no_data: warn }
`))
	if err != nil {
		t.Fatal(err)
	}
	want0 := &config.HTTPRequest{On: "api", Method: "POST", Path: "/orders", ExpectStatus: 201, ExpectBody: "ord_"}
	if !reflect.DeepEqual(cfg.Checks[0].HTTP, want0) {
		t.Errorf("http check = %+v", cfg.Checks[0].HTTP)
	}
	want1 := &config.HTTPRequest{On: "api", Method: "GET", Path: "/healthz", ExpectStatus: 200}
	if !reflect.DeepEqual(cfg.Checks[1].HTTP, want1) {
		t.Errorf("http check with default method = %+v", cfg.Checks[1].HTTP)
	}
	if c := cfg.Checks[2]; c.Name != "settled" || *c.SQL != (config.SQL{On: "postgres", Query: "select id from orders where status = 'pending'"}) {
		t.Errorf("named sql check = %+v %+v", c, c.SQL)
	}
	if c := cfg.Checks[3]; c.Name != "sql-4" || c.SQL.Query != "select 2" {
		t.Errorf("unnamed sql check = %+v %+v", c, c.SQL)
	}
	if slo := cfg.Checks[4].SLO; slo.MaxLatency != 250*time.Millisecond || slo.MaxRate != 0 {
		t.Errorf("slo on latency = %+v", slo)
	}
	if m := cfg.Checks[5].Metric; m.Min == nil || *m.Min != 1 || m.Max == nil || *m.Max != 3 || m.NoData != config.Warn {
		t.Errorf("metric = %+v", m)
	}
}

// Unnamed scenario checks count on from the top-level list, so every check
// a scenario runs has a distinct name.
func TestScenarioChecks(t *testing.T) {
	cfg := parse(t, `checks:
  - sql: { on: postgres, query: select 1 }
scenarios:
  a:
    checks:
      - sql: { on: postgres, query: select 2 }
      - { name: mine, recovers: { service: payments, within: 30s } }
  b: {}
`)
	var names []string
	for _, c := range cfg.Scenarios[0].Checks {
		names = append(names, c.Name)
	}
	if !reflect.DeepEqual(names, []string{"sql-2", "mine"}) || cfg.Checks[0].Name != "sql-1" {
		t.Errorf("scenario check names = %q, top-level %q", names, cfg.Checks[0].Name)
	}
	if cfg.Scenarios[1].Checks != nil {
		t.Errorf("scenario without checks = %+v", cfg.Scenarios[1].Checks)
	}
}

// requires and not_exercised decode on any check kind, in file order, with
// edge names canonical.
func TestRequiresAndNotExercised(t *testing.T) {
	cfg := parse(t, `checks:
  - image: x
    requires: [ { requests: { edge: checkout->payments, min: 16 } } ]
    not_exercised: warn
  - sql: { on: postgres, query: select 2 }
    requires:
      - requests: { service: payments, min: 1 }
      - sql: { on: postgres, query: select 1 }
    not_exercised: fail
  - sql: { on: postgres, query: select 3 }
`)
	want := []struct {
		requires     []config.Requirement
		notExercised config.Severity
	}{
		{[]config.Requirement{{Kind: config.RequestsRequirement, Requests: &config.Requests{Edge: "checkout -> payments", Min: 16}}}, config.Warn},
		{[]config.Requirement{
			{Kind: config.RequestsRequirement, Requests: &config.Requests{Service: "payments", Min: 1}},
			{Kind: config.SQLRequirement, SQL: &config.SQL{On: "postgres", Query: "select 1"}},
		}, config.Fail},
		{nil, ""},
	}
	for i, w := range want {
		c := cfg.Checks[i]
		if !reflect.DeepEqual(c.Requires, w.requires) || c.NotExercised != w.notExercised {
			t.Errorf("checks[%d] requires %+v, not_exercised %q; want %+v, %q", i, c.Requires, c.NotExercised, w.requires, w.notExercised)
		}
	}
	if img := cfg.Checks[0].Image; img == nil || img.Image != "x" {
		t.Errorf("image check with requires = %+v", img)
	}
}

func TestSystemAndScenarioShapes(t *testing.T) {
	cfg, err := config.Parse("kazu.yaml", []byte("system: { manifests: ./k8s/rendered }\ntraffic: { image: x }\nscenarios:\n  baseline:\n  empty: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.System != (config.System{Manifests: "./k8s/rendered"}) {
		t.Errorf("system = %+v", cfg.System)
	}
	if len(cfg.Scenarios) != 2 || cfg.Scenarios[0].Name != "baseline" || cfg.Scenarios[0].Faults != nil || cfg.Scenarios[1].Faults != nil {
		t.Errorf("empty scenarios = %+v", cfg.Scenarios)
	}
	cfg = parse(t, "scenarios: { a: { traffic: { command: [], volumes: [] } } }\n")
	if cmd := cfg.Scenarios[0].Traffic.Command; cmd == nil || len(cmd) != 0 {
		t.Errorf("command: [] = %#v, want an empty slice (replace), not nil (keep)", cmd)
	}
	if vols := cfg.Scenarios[0].Traffic.Volumes; vols == nil || len(vols) != 0 {
		t.Errorf("volumes: [] = %#v, want an empty slice (replace), not nil (keep)", vols)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"empty file", "", "the file is empty"},
		{"comments only", "# nothing\n", "the file is empty"},
		{"second document", base + "---\nsystem: other.yml\n", "more than one YAML document"},
		{"invalid yaml", "system: [\n", "invalid YAML"},
		{"scalar root", "hello\n", "the file must be a map"},
		{"merge key that is not a map", base + "scenarios: { a: { <<: 5 } }\n", "a merge key (<<) takes a map or a list of maps"},
		{"merge list with a non-map", base + "scenarios: { a: { <<: [5] } }\n", "a merge key (<<) takes a map or a list of maps"},
		{"aliases that expand past the node limit", aliasBomb(9), "the file nests or repeats aliases too deeply to read"},
		{"nesting past the depth limit", base + "x-deep: " + strings.Repeat("[", 101) + strings.Repeat("]", 101) + "\n", "the file nests or repeats aliases too deeply to read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Parse("kazu.yaml", []byte(tt.src))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
	if _, err := config.Load("testdata/missing.yaml"); err == nil || !strings.Contains(err.Error(), "missing.yaml") {
		t.Errorf("Load of a missing file = %v", err)
	}
}

// aliasBomb is a few lines of YAML whose aliases expand to 9^levels nodes.
func aliasBomb(levels int) string {
	var b strings.Builder
	b.WriteString("l0: &l0 [x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < levels; i++ {
		ref := fmt.Sprintf("*l%d", i-1)
		fmt.Fprintf(&b, "l%d: &l%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(ref+", ", 9), ", "))
	}
	return b.String()
}

// YAML anchors and merge keys mean what they mean in compose files.
func TestAnchorsAndMerges(t *testing.T) {
	_, err := config.Parse("kazu.yaml", []byte(base+`
x-fault: &slow { fault: latency, delay: 1s, after: 20s }
scenarios:
  a:
    faults:
      - { <<: *slow, edge: checkout -> payments }
`))
	// x- keys are compose's extension convention; Kazu doesn't take them.
	if err == nil || !strings.Contains(err.Error(), "x-fault") {
		t.Fatalf("x-fault should be rejected by name: %v", err)
	}

	cfg := parse(t, `
scenarios:
  a:
    faults:
      - &slow { edge: checkout -> payments, fault: latency, delay: 1s, after: 20s }
      - { <<: *slow, edge: payments -> postgres, delay: 2s }
`)
	f := cfg.Scenarios[0].Faults[1]
	if f.Edge != "payments -> postgres" || f.Delay != 2*time.Second || f.After != 20*time.Second {
		t.Errorf("explicit keys win over merged: %+v", f)
	}

	cfg = parse(t, `
scenarios:
  a:
    env:
      checkout: &one { A: 1, B: 1 }
      payments: &two { B: 2, C: 2 }
      worker: { <<: [*one, *two] }
`)
	if got := cfg.Scenarios[0].Env[2].Vars; !reflect.DeepEqual(got, map[string]string{"A": "1", "B": "1", "C": "2"}) {
		t.Errorf("first source wins in a merge list: %v", got)
	}
}

func TestEnvironmentForms(t *testing.T) {
	cfg, err := config.Parse("kazu.yaml", []byte(`system: docker-compose.yml
traffic:
  image: grafana/k6:1.0.0
  environment: [FLOW=browse, RATE=50, "EMPTY=", "URL=a=b"]
scenarios:
  a:
    env: { checkout: { RETRIES: 3, FAST: true, SCALE: 1.50 } }
    traffic: { environment: { RATE: 10 } }
`))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"FLOW": "browse", "RATE": "50", "EMPTY": "", "URL": "a=b"}; !reflect.DeepEqual(cfg.Traffic.Environment, want) {
		t.Errorf("list environment = %v", cfg.Traffic.Environment)
	}
	s := cfg.Scenarios[0]
	if want := map[string]string{"RETRIES": "3", "FAST": "true", "SCALE": "1.50"}; !reflect.DeepEqual(s.Env[0].Vars, want) {
		t.Errorf("scenario env keeps written text = %v", s.Env[0].Vars)
	}
	if s.Traffic.Command != nil || s.Traffic.Environment["RATE"] != "10" {
		t.Errorf("traffic override = %+v", s.Traffic)
	}
}
