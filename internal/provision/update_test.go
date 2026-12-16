// Copyright (C) 2026 Intel Corporation
// SPDX-License-Identifier: Apache-2.0

package provision

import (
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
	"github.com/spf13/viper"
)

const (
	subscriberPath = "/api/subscriber/imsi-"
	groupPath      = "/config/v1/device-group/"
	slicePath      = "/config/v1/network-slice/"
)

// fakeWebui records the requests it has answered, in the order it answered them.
type fakeWebui struct {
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
	f.mu.Lock()
	f.requests = append(f.requests, req.Method+" "+req.URL.Path)
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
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
	webui := &fakeWebui{}
	server := httptest.NewServer(webui)
	t.Cleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return webui, endpoint
}

func TestUpdateConfigSendsInOrder(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 1, 1))
	startSender(t, file)

	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 2, 2))
	if err := UpdateConfig(file); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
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

func TestUpdateConfigUnchangedSendsNothing(t *testing.T) {
	webui, endpoint := startWebui(t)
	file := mountConfigMap(t, t.TempDir(), "..v1", testConfig(endpoint, 2, 2))
	startSender(t, file)

	if err := UpdateConfig(file); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if requests := webui.seen(); len(requests) != 0 {
		t.Errorf("webui got %q for an unchanged config, want nothing", requests)
	}
}

func TestWatchConfigAppliesConfigMapUpdates(t *testing.T) {
	webui, endpoint := startWebui(t)
	dir := t.TempDir()
	file := mountConfigMap(t, dir, "..v1", testConfig(endpoint, 3, 3))
	startSender(t, file)

	waitFor := func(expected []string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !slices.Equal(webui.seen(), expected) {
			if time.Now().After(deadline) {
				t.Fatalf("webui got %q, want %q", webui.seen(), expected)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	update := []string{"PUT " + groupPath + "group1", "PUT " + slicePath + "slice1"}

	// Changed after the config was loaded and before the watch: applied when the watch starts.
	mountConfigMap(t, dir, "..v2", testConfig(endpoint, 3, 2))
	WatchConfig()
	waitFor(update)

	mountConfigMap(t, dir, "..v3", testConfig(endpoint, 3, 1))
	waitFor(slices.Concat(update, update))

	// The webui has its answer before the reload returns: let it finish with the running config,
	// which the other tests replace.
	updateMu.Lock()
	defer updateMu.Unlock()
}
