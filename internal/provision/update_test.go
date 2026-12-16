// Copyright (C) 2026 Intel Corporation
// SPDX-License-Identifier: Apache-2.0

package provision

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/omec-project/simapp/internal/factory"
	"github.com/omec-project/simapp/internal/logger"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"go.yaml.in/yaml/v4"
)

const (
	subscriberPath = "/api/subscriber/imsi-"
	groupPath      = "/config/v1/device-group/"
	slicePath      = "/config/v1/network-slice/"
)

// fakeWebui records the requests it has answered, in the order it answered them.
type fakeWebui struct {
	// answers is the status of a request that is not answered with 200 OK.
	answers  map[string]int
	requests []string
	mu       sync.Mutex
}

func (f *fakeWebui) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// Answer what has to go first last, so that a sender that does not wait is caught.
	switch {
	case strings.HasPrefix(req.URL.Path, subscriberPath):
		time.Sleep(60 * time.Millisecond)
	case strings.HasPrefix(req.URL.Path, groupPath):
		time.Sleep(30 * time.Millisecond)
	}
	request := req.Method + " " + req.URL.Path
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, request)
	if status, found := f.answers[request]; found {
		w.WriteHeader(status)
	}
}

// answer sets the status of a request, or with 200 OK removes it.
func (f *fakeWebui) answer(request string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if status == http.StatusOK {
		delete(f.answers, request)
	} else {
		f.answers[request] = status
	}
}

func (f *fakeWebui) waitFor(t *testing.T, expected []string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Equal(f.seen(), expected) {
		if time.Now().After(deadline) {
			t.Fatalf("webui got %q, want %q", f.seen(), expected)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *fakeWebui) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func (f *fakeWebui) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requests)
}

// testConfig is a config with subscribers 1 to lastSubscriber, and the first groupSize of them in
// group1, which slice1 uses.
func testConfig(endpoint *url.URL, lastSubscriber, groupSize int) string {
	var imsis []string
	for i := 1; i <= groupSize; i++ {
		imsis = append(imsis, fmt.Sprintf("%q", fmt.Sprintf("%015d", i)))
	}
	return fmt.Sprintf(`
logger: {APP: {debugLevel: info}}
configuration:
  sub-provision-endpt: {addr: %s, port: "%s"}
  subscribers:
  - {ueId-start: "000000000000001", ueId-end: "%015d", plmnId: "00101"}
  device-groups:
  - {name: group1, imsis: [%s]}
  network-slices:
  - name: slice1
    slice-id: {sst: "1", sd: "010203"}
    site-device-group: [group1]
    site-info: {site-name: site1, plmn: {mcc: "001", mnc: "01"}, upf: {upf-name: upf, upf-port: 8805}}
`, endpoint.Hostname(), endpoint.Port(), lastSubscriber, strings.Join(imsis, ", "))
}

// mountConfigMap lays content out the way the kubelet does, with the file a link into a
// directory that an update replaces, and returns the path of the file.
func mountConfigMap(t *testing.T, dir, version, content string) string {
	t.Helper()
	if err := os.Mkdir(filepath.Join(dir, version), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, version, "simapp.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(version, filepath.Join(dir, "..data_tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "simapp.yaml")
	if _, err := os.Lstat(file); os.IsNotExist(err) {
		if err := os.Symlink(filepath.Join("..data", "simapp.yaml"), file); err != nil {
			t.Fatal(err)
		}
	}
	return file
}

// startSender loads the config file and sends to webui what the test dispatches.
func startSender(t *testing.T, file string) {
	t.Helper()
	viper.Reset()
	var endpoint factory.SubProvisionEndpt
	if err := factory.InitConfigFactory(file, &endpoint); err != nil {
		t.Fatalf("load config: %v", err)
	}
	InitClient(nil)
	InitMsgChan()
	done := make(chan struct{})
	go func() {
		SendMessage(MsgChan, endpoint)
		close(done)
	}()
	t.Cleanup(func() {
		close(MsgChan)
		<-done
	})
}

func startWebui(t *testing.T) (*fakeWebui, *url.URL) {
	t.Helper()
	webui := &fakeWebui{answers: make(map[string]int)}
	server := httptest.NewServer(webui)
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return webui, endpoint
}

// update applies the config file and sends the changes.
func update(t *testing.T, p *provisioner, file string) error {
	t.Helper()
	config, err := readConfig(file)
	if err != nil {
		t.Fatalf("readConfig: %v", err)
	}
	p.apply(config)
	return p.send(t.Context())
}

// startRun starts Run and ends it with the test.
func startRun(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() { Run(ctx) })
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
}

func TestUpdateSendsInOrder(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)
	p := newProvisioner(factory.SimappConfig.Configuration)

	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 2, 2))
	if err := update(t, p, file); err != nil {
		t.Fatalf("update: %v", err)
	}

	expected := []string{
		"POST " + subscriberPath + "000000000000002",
		"PUT " + groupPath + "group1",
		"PUT " + slicePath + "slice1",
	}
	if requests := webui.seen(); !slices.Equal(requests, expected) {
		t.Errorf("webui got %q, want %q", requests, expected)
	}
}

func TestUpdateUnchangedSendsNothing(t *testing.T) {
	webui, endpoint := startWebui(t)
	file := mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 2, 2))
	startSender(t, file)

	if err := update(t, newProvisioner(factory.SimappConfig.Configuration), file); err != nil {
		t.Fatalf("update: %v", err)
	}
	if requests := webui.seen(); len(requests) != 0 {
		t.Errorf("webui got %q for an unchanged config, want nothing", requests)
	}
}

// A slice may have no upf: a reload must not crash on it.
func TestUpdateUnchangedWithoutUpf(t *testing.T) {
	webui, endpoint := startWebui(t)
	config := strings.Replace(testConfig(endpoint, 1, 1), ", upf: {upf-name: upf, upf-port: 8805}", "", 1)
	file := mountConfigMap(t, t.TempDir(), "..v1", config)
	startSender(t, file)
	if factory.SimappConfig.Configuration.NetworkSlice[0].SiteInfo.Upf != nil {
		t.Fatal("the test config has a upf")
	}

	if err := update(t, newProvisioner(factory.SimappConfig.Configuration), file); err != nil {
		t.Fatalf("update: %v", err)
	}
	if requests := webui.seen(); len(requests) != 0 {
		t.Errorf("webui got %q for an unchanged config, want nothing", requests)
	}
}

func TestUpdateAddsAndDeletesSubscribers(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	config := testConfig(endpoint, 3, 1)
	file := mountConfigMap(t, dir, "..v1", config)
	startSender(t, file)

	// 1 to 3 become 2 to 4, in two ranges that overlap.
	mountConfigMap(t, dir, "..v2", strings.Replace(config,
		`{ueId-start: "000000000000001", ueId-end: "000000000000003", plmnId: "00101"}`,
		`{ueId-start: "000000000000002", ueId-end: "000000000000003", plmnId: "00101"}
  - {ueId-start: "000000000000003", ueId-end: "000000000000004", plmnId: "00101"}`, 1))
	if err := update(t, newProvisioner(factory.SimappConfig.Configuration), file); err != nil {
		t.Fatalf("update: %v", err)
	}

	expected := []string{
		"DELETE " + subscriberPath + "000000000000001",
		"POST " + subscriberPath + "000000000000004",
	}
	requests := webui.seen()
	slices.Sort(requests) // subscribers are sent in parallel
	if !slices.Equal(requests, expected) {
		t.Errorf("webui got %q, want %q", requests, expected)
	}
}

// BenchmarkApplyUnchanged reloads an unchanged config: the time has to grow with the number
// of subscribers and not with its square, whether they are in one range or in one range each.
func BenchmarkApplyUnchanged(b *testing.B) {
	logger.SetLogLevel(zap.ErrorLevel)
	b.Cleanup(func() { logger.SetLogLevel(zap.InfoLevel) })
	for _, count := range []int{10_000, 20_000, 40_000} {
		var ranges strings.Builder
		for i := 1; i <= count; i++ {
			fmt.Fprintf(&ranges, "  - {ueId-start: \"%015d\", ueId-end: \"%015d\"}\n", i, i)
		}
		for name, subscribers := range map[string]string{
			"one range":   fmt.Sprintf("  - {ueId-start: \"%015d\", ueId-end: \"%015d\"}\n", 1, count),
			"many ranges": ranges.String(),
		} {
			b.Run(fmt.Sprintf("%s/%d", name, count), func(b *testing.B) {
				content := []byte("configuration:\n  subscribers:\n" + subscribers)
				var config factory.Config
				if err := yaml.Unmarshal(content, &config); err != nil {
					b.Fatal(err)
				}
				p := newProvisioner(config.Configuration)
				for b.Loop() {
					p.apply(config.Configuration)
				}
				if len(p.subscribers) != 0 {
					b.Fatalf("%d changes in an unchanged config", len(p.subscribers))
				}
			})
		}
	}
}

// provisioned is what the webui gets of a testConfig with one subscriber.
var provisioned = []string{
	"POST " + subscriberPath + "000000000000001",
	"POST " + groupPath + "group1",
	"POST " + slicePath + "slice1",
}

func TestRunAppliesConfigMapUpdates(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 2, 1))
	startSender(t, file)

	// Changed after the config was loaded and before the watch.
	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 1, 1))
	startRun(t)
	webui.waitFor(t, provisioned)

	// A file that cannot be loaded changes nothing.
	mountConfigMap(t, dir, "..v3", "configuration: [")
	mountConfigMap(t, dir, "..v4", testConfig(endpoint, 1, 0))
	webui.waitFor(t, slices.Concat(provisioned, []string{"PUT " + groupPath + "group1", "PUT " + slicePath + "slice1"}))
}

// The webui fails a subscriber of the initial config, or of a later one, for as long as it is
// asked. The change that removes the subscriber has to get through.
func TestRunChangeInterruptsRetries(t *testing.T) {
	for _, initial := range []bool{true, false} {
		t.Run(fmt.Sprintf("initial=%v", initial), func(t *testing.T) {
			webui, endpoint := startWebui(t)
			failing := "POST " + subscriberPath + "000000000000002"
			webui.answer(failing, http.StatusInternalServerError)
			dir := t.TempDir()
			var expected []string
			if initial {
				startSender(t, mountConfigMap(t, dir, "..v1", testConfig(endpoint, 2, 1)))
				startRun(t)
				for !slices.Contains(webui.seen(), failing) {
					time.Sleep(10 * time.Millisecond)
				}
			} else {
				startSender(t, mountConfigMap(t, dir, "..v1", testConfig(endpoint, 1, 1)))
				startRun(t)
				webui.waitFor(t, provisioned)
				mountConfigMap(t, dir, "..v2", testConfig(endpoint, 2, 1))
				expected = slices.Concat(provisioned, []string{failing})
				webui.waitFor(t, expected)
			}

			mountConfigMap(t, dir, "..v3", testConfig(endpoint, 1, 1))
			deleted := "DELETE " + subscriberPath + "000000000000002"
			if !initial {
				webui.waitFor(t, append(expected, deleted))
				return
			}
			deadline := time.Now().Add(5 * time.Second)
			for !slices.Contains(webui.seen(), provisioned[2]) {
				if time.Now().After(deadline) {
					t.Fatalf("webui got %q, want the slice too", webui.seen())
				}
				time.Sleep(10 * time.Millisecond)
			}
			if requests := webui.seen(); !slices.Contains(requests, deleted) {
				t.Errorf("webui got %q, want %q too", requests, deleted)
			}
		})
	}
}

// More requests fail than the workers and the queue hold, so that the dispatcher is blocked too.
func TestRunChangeInterruptsFullQueue(t *testing.T) {
	const lastSubscriber = 300
	webui, endpoint := startWebui(t)
	for i := 2; i <= lastSubscriber; i++ {
		webui.answer(fmt.Sprintf("POST %s%015d", subscriberPath, i), http.StatusInternalServerError)
	}
	dir := t.TempDir()
	startSender(t, mountConfigMap(t, dir, "..v1", testConfig(endpoint, lastSubscriber, 1)))
	startRun(t)
	for len(webui.seen()) < 50 {
		time.Sleep(10 * time.Millisecond)
	}

	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 1, 1))
	deadline := time.Now().Add(5 * time.Second)
	for !slices.Contains(webui.seen(), provisioned[2]) {
		if time.Now().After(deadline) {
			t.Fatal("webui did not get the slice")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// What the webui refused is sent again with the next update, with the slice that depends on it.
func TestUpdateSendsRefusedAgain(t *testing.T) {
	webui, endpoint := startWebui(t)
	file := mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)
	p := newProvisioner(&factory.Configuration{})

	webui.answer(provisioned[1], http.StatusBadRequest)
	if err := update(t, p, file); err == nil {
		t.Error("update returned no error for a refused group")
	}
	webui.answer(provisioned[1], http.StatusOK)
	if err := update(t, p, file); err != nil {
		t.Errorf("update: %v", err)
	}
	expected := slices.Concat(provisioned, []string{provisioned[1], "PUT " + slicePath + "slice1"})
	if requests := webui.seen(); !slices.Equal(requests, expected) {
		t.Errorf("webui got %q, want %q", requests, expected)
	}
}

// Deleting what the webui does not have is not a failure.
func TestUpdateDeletesMissing(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 2, 1))
	startSender(t, file)
	webui.answer("DELETE "+subscriberPath+"000000000000002", http.StatusNotFound)

	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 1, 1))
	if err := update(t, newProvisioner(factory.SimappConfig.Configuration), file); err != nil {
		t.Errorf("update: %v", err)
	}
}

// A synchronization requested while subscribers are being sent waits for its turn.
func TestSynchronizeKeepsOrder(t *testing.T) {
	webui, endpoint := startWebui(t)
	startSender(t, mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 1, 1)))
	Synchronize()
	startRun(t)
	webui.waitFor(t, provisioned)

	Synchronize()
	webui.waitFor(t, slices.Concat(provisioned, provisioned[1:]))
}

// pending returns a provisioner with testConfig(1, 1) accepted by the webui, except that the item
// of the path is then removed with a DELETE that is refused. The requests so far are forgotten.
func pending(t *testing.T, webui *fakeWebui, endpoint *url.URL, path string) (*provisioner, *factory.Configuration) {
	t.Helper()
	file := mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)
	config, err := readConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	removed := *config
	switch {
	case strings.HasPrefix(path, subscriberPath):
		removed.Subscriber = nil
	case strings.HasPrefix(path, groupPath):
		removed.DevGroup = nil
	default:
		removed.NetworkSlice = nil
	}
	p := newProvisioner(config)
	webui.answer("DELETE "+path, http.StatusBadRequest)
	p.apply(&removed)
	if err := p.send(t.Context()); err == nil {
		t.Fatal("send returned no error for a refused DELETE")
	}
	webui.answer("DELETE "+path, http.StatusOK)
	webui.forget()
	return p, config
}

// An item that comes back before its DELETE is accepted is still deleted, and then created: the
// webui answers the POST of a subscriber it has with a conflict and keeps the old one, and refuses
// another PLMN for a slice it has. What depends on the item is sent too.
func TestUpdateDeletesBeforeCreatingAgain(t *testing.T) {
	tests := []struct {
		path       string
		dependents []string
	}{
		{path: subscriberPath + "000000000000001", dependents: []string{"PUT " + groupPath + "group1", "PUT " + slicePath + "slice1"}},
		{path: groupPath + "group1", dependents: []string{"PUT " + slicePath + "slice1"}},
		{path: slicePath + "slice1"},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			webui, endpoint := startWebui(t)
			p, config := pending(t, webui, endpoint, test.path)

			p.apply(config)
			if err := p.send(t.Context()); err != nil {
				t.Errorf("send: %v", err)
			}
			expected := append([]string{"DELETE " + test.path, "POST " + test.path}, test.dependents...)
			if requests := webui.seen(); !slices.Equal(requests, expected) {
				t.Errorf("webui got %q, want %q", requests, expected)
			}
		})
	}
}

// A synchronization keeps the changes that are pending as they are.
func TestSynchronizeKeepsPendingChanges(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)
	p := newProvisioner(factory.SimappConfig.Configuration)
	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 1, 0))
	config, err := readConfig(file)
	if err != nil {
		t.Fatal(err)
	}

	p.apply(config)
	p.synchronize()
	if err := p.send(t.Context()); err != nil {
		t.Errorf("send: %v", err)
	}
	expected := []string{"PUT " + groupPath + "group1", "PUT " + slicePath + "slice1"}
	if requests := webui.seen(); !slices.Equal(requests, expected) {
		t.Errorf("webui got %q, want %q", requests, expected)
	}
}

// A group or a slice the webui already has gets the settings of the config.
func TestConflictIsUpdated(t *testing.T) {
	webui, endpoint := startWebui(t)
	file := mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)
	for _, request := range provisioned {
		webui.answer(request, http.StatusConflict)
	}

	if err := update(t, newProvisioner(&factory.Configuration{}), file); err != nil {
		t.Errorf("update: %v", err)
	}
	expected := []string{
		provisioned[0],
		provisioned[1], "PUT " + groupPath + "group1",
		provisioned[2], "PUT " + slicePath + "slice1",
	}
	if requests := webui.seen(); !slices.Equal(requests, expected) {
		t.Errorf("webui got %q, want %q", requests, expected)
	}
}

// The webui builds no policy data for a subscriber it refused. Once it accepts the subscriber, the
// groups with it and their slices have to be sent again, and only those.
func TestUpdateSendsDependentsOfRefusedSubscriberAgain(t *testing.T) {
	for name, group := range map[string]string{
		"list":  `imsis: ["000000000000002"]`,
		"range": `imsi-start: "000000000000002", imsi-end: "000000000000002"`,
	} {
		t.Run(name, func(t *testing.T) {
			webui, endpoint := startWebui(t)
			config := strings.Replace(testConfig(endpoint, 2, 1), "  network-slices:\n",
				"  - {name: group2, "+group+"}\n  network-slices:\n  - {name: slice2, site-device-group: [group2]}\n", 1)
			file := mountConfigMap(t, t.TempDir(), "..v1", config)
			startSender(t, file)
			p := newProvisioner(&factory.Configuration{})

			refused := "POST " + subscriberPath + "000000000000002"
			webui.answer(refused, http.StatusBadRequest)
			if err := update(t, p, file); err == nil {
				t.Error("update returned no error for a refused subscriber")
			}
			// One bad subscriber does not keep the rest of the network from being configured.
			for _, request := range []string{"POST " + groupPath + "group2", "POST " + slicePath + "slice2", provisioned[2]} {
				if requests := webui.seen(); !slices.Contains(requests, request) {
					t.Errorf("webui got %q, want %q too", requests, request)
				}
			}

			webui.answer(refused, http.StatusOK)
			webui.forget()
			if err := update(t, p, file); err != nil {
				t.Errorf("update: %v", err)
			}
			expected := []string{refused, "PUT " + groupPath + "group2", "PUT " + slicePath + "slice2"}
			if requests := webui.seen(); !slices.Equal(requests, expected) {
				t.Errorf("webui got %q, want %q", requests, expected)
			}
		})
	}
}
