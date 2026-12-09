package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenDeviceRequestHonorsChangedExpiry(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	app := &App{store: store}
	now := time.Now().UTC()
	first := now.AddDate(0, 0, 7).Format(time.DateOnly)
	earlier := now.AddDate(0, 0, 1).Format(time.DateOnly)
	if _, err := app.createDevice(createDeviceForm{
		Name: "Fixture", Username: "fixture", Password: "fixture-only", deviceSubscription: deviceSubscription{Expiry: first},
	}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/output/m3u?username=fixture&password=fixture-only", nil)
	stream, request, finish := app.beginDeviceRequest(httptest.NewRecorder(), r, "fixture", "", "")
	if stream == nil {
		t.Fatal("could not open device request")
	}
	defer finish()
	setExpiry := func(action, date string) {
		t.Helper()
		change := httptest.NewRequest("PUT", "/", strings.NewReader(fmt.Sprintf(`{"Expiry":%q}`, date)))
		if _, err := app.changeDeviceSubscription(change, httptest.NewRecorder(), "fixture", action); err != nil {
			t.Fatal(err)
		}
		app.deviceActivity.mu.Lock()
		defer app.deviceActivity.mu.Unlock()
		if end := (deviceSubscription{Expiry: date}).ends(); !request.expires.Equal(end) {
			t.Fatalf("open request expires at %v, want %v", request.expires, end)
		}
		if stream.Context().Err() != nil {
			t.Fatal("changing an active expiry disconnected the stream early")
		}
	}
	setExpiry("subscription", earlier)
	setExpiry("extend", first)
	setExpiry("extend", "")

	app.deviceActivity.mu.Lock()
	app.deviceActivity.setRequestExpiry(request, time.Now().Add(10*time.Millisecond))
	app.deviceActivity.mu.Unlock()
	select {
	case <-stream.Context().Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the new cutoff did not cancel the open request")
	}
}

func TestDeviceCreateIdempotencySubscriptionsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.db.Close() }()
	a := &App{store: store, tuner: DisabledTuner{}}
	call := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		if strings.HasPrefix(path, "/api/") {
			a.api(w, r)
		} else {
			a.handler().ServeHTTP(w, r)
		}
		if w.Code != status {
			t.Fatalf("%s: HTTP %d, wanted %d: %s", path, w.Code, status, w.Body)
		}
		return w
	}
	const body = `{"Name":"Fixture","Username":"fixture","Password":"fixture!#","RequestID":"create1","MaxStreams":2,"Months":3,"Notes":"trial"}`
	started, resume, catalogDone := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		catalogDone <- store.update(func(s *State) error {
			close(started)
			<-resume
			s.NextChannel++
			return nil
		})
	}()
	<-started
	created := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		a.api(rec, httptest.NewRequest("POST", "/api/devices", strings.NewReader(body)))
		created <- rec
	}()
	var first *httptest.ResponseRecorder
	select {
	case first = <-created:
		close(resume)
	case <-time.After(2 * time.Second):
		close(resume)
		<-catalogDone
		<-created
		t.Fatal("device create waited for a concurrent catalog update")
	}
	if err := <-catalogDone; err != nil {
		t.Fatal(err)
	}
	retry := call("POST", "/api/devices", body, 200)
	if first.Code != 200 || first.Body.String() != retry.Body.String() || !strings.Contains(retry.Body.String(), "fixture!#") {
		t.Fatal("idempotent creation did not return the original custom credentials")
	}
	call("POST", "/api/devices", `{"Name":"Duplicate","Username":"fixture"}`, 400)
	for _, attempt := range []struct{ path, body string }{
		{"/api/devices", `{"Name":"Short","Username":"short","Password":"x"}`},
		{"/api/devices/fixture/reset-password", `{"Password":"😀😀"}`},
	} {
		w := call("POST", attempt.path, attempt.body, 400)
		if !strings.Contains(w.Body.String(), "at least 8 characters") {
			t.Fatalf("%s gave no actionable password error: %s", attempt.path, w.Body)
		}
	}
	generated := call("POST", "/api/devices", `{"Name":"Automatic","Username":"auto","RequestID":"create2"}`, 200)
	if credentials := decodeVODFixture[deviceCredentials](t, generated.Body.Bytes()); len(credentials.Password) != 36 {
		t.Fatal("blank password did not use the generator")
	}
	base := "?username=fixture&password=fixture%21%23"
	if w := call("GET", "/player_api.php"+base, "", 200); !strings.Contains(w.Body.String(), `"auth":1`) ||
		!strings.Contains(w.Body.String(), `"max_connections":"2"`) || !strings.Contains(w.Body.String(), `"exp_date":"`) {
		t.Fatal("Xtream account info did not show the creation limit and expiry")
	}
	if w := call("GET", "/api/accounts", "", 200); !strings.Contains(w.Body.String(), `"Notes":"trial"`) ||
		!strings.Contains(w.Body.String(), `"LastSeen":"`) || strings.Contains(w.Body.String(), "fixture!#") {
		t.Fatal("accounts did not show subscription and activity without credentials")
	}
	call("PUT", "/api/devices/fixture/subscription", `{"Start":"2020-01-01","Expiry":"2020-02-01"}`, 200)
	if w := call("GET", "/player_api.php"+base+"&action=get_live_streams", "", 200); !strings.Contains(w.Body.String(), `"auth":0`) ||
		!strings.Contains(w.Body.String(), `"status":"Expired"`) {
		t.Fatal("expired account not rejected by Xtream")
	}
	for _, path := range []string{"/output/m3u" + base, "/output/epg" + base, "/live/fixture/fixture%21%23/1.ts", "/movie/fixture/fixture%21%23/1.mp4", "/hls/fixture/fixture%21%23/1/copy/index.m3u8"} {
		call("GET", path, "", 403)
	}
	call("POST", "/api/devices/fixture/extend", `{"Months":24}`, 200)
	call("GET", "/output/m3u"+base, "", 200)
	call("PUT", "/api/devices/fixture/subscription", `{"Suspended":true,"Notes":"paused"}`, 200)
	call("GET", "/output/m3u"+base, "", 403)
	call("POST", "/api/devices/fixture/reset-password", `{"Password":"new-fixture"}`, 200)
	if credentials := decodeVODFixture[deviceCredentials](t, call("POST", "/api/devices/fixture/reset-password", `{}`, 200).Body.Bytes()); len(credentials.Password) != 36 {
		t.Fatal("blank reset password did not use the generator")
	}
	call("GET", "/output/m3u"+base, "", 401)
	if err := store.db.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := store.snapshot()
	if s.NextChannel != 2 || s.DevicePlayback["fixture"].MaxStreams != 2 || !s.DeviceSubscriptions["fixture"].Suspended {
		t.Fatal("catalog or device settings were lost on reopen")
	}
}

func TestDeviceLimitAcrossLiveVODAndReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	live, _, _ := mediaFixture(t, generatedTS(t), 0xaa, nil, false)
	defer live.Close()
	vodStarted := make(chan struct{}, 4)
	vod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write([]byte("fixture movie"))
		w.(http.Flusher).Flush()
		vodStarted <- struct{}{}
		<-r.Context().Done()
	}))
	defer vod.Close()
	app, e := streamFixtureApp(ctx, live.URL, "")
	state := e.state()
	state.DevicePlayback["one"] = devicePlayback{MaxStreams: 2}
	state.Providers["v"] = &Provider{ID: "v", Kind: "xtream", Name: "VOD fixture", Enabled: true, URL: vod.URL, MaxConnections: 2}
	app.vod = newVODLibrary()
	app.vod.entries["42"] = vodEntry{id: "42", name: "Fixture movie", genre: "Action",
		sources: []vodSource{{"v", "42", "mp4", vodAccount(state.Providers["v"])}}}
	server := httptest.NewServer(app.handler())
	defer server.Close()
	start := func(path string) (*http.Response, context.CancelFunc) {
		t.Helper()
		clientCtx, stop := context.WithCancel(ctx)
		req, err := http.NewRequestWithContext(clientCtx, "GET", server.URL+path, nil)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		return resp, stop
	}
	raw := "/live/one/fixture-only/1.ts"
	resp, stopLive := start(raw)
	defer stopLive()
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("initial live stream: HTTP %d", resp.StatusCode)
	}
	second, stopSecond := start(raw)
	defer stopSecond()
	defer second.Body.Close()
	if second.StatusCode != 200 || e.deviceCount("one") != 2 {
		t.Fatalf("matching live viewers must coexist while a slot is free: HTTP %d, active=%d", second.StatusCode, e.deviceCount("one"))
	}
	stopSecond()
	for e.deviceCount("one") != 1 {
		select {
		case <-ctx.Done():
			t.Fatal("closing the second viewer did not leave only the first viewer")
		case <-time.After(time.Millisecond):
		}
	}
	watchCtx, stopVOD := context.WithCancel(ctx)
	defer stopVOD()
	vodDone := make(chan struct{})
	go func() {
		defer close(vodDone)
		app.handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/movie/one/fixture-only/42.mp4", nil).WithContext(watchCtx))
	}()
	select {
	case <-vodStarted:
	case <-ctx.Done():
		t.Fatal("VOD did not start")
	}
	if n := e.deviceCount("one"); n != 2 {
		t.Fatalf("live + VOD counted as %d streams", n)
	}
	w := httptest.NewRecorder()
	app.handler().ServeHTTP(w, httptest.NewRequest("GET", "/live/one/fixture-only/2.ts", nil))
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "Device stream limit reached") {
		t.Fatalf("N+1th stream: HTTP %d, %s", w.Code, w.Body)
	}
	reconnect, stopReconnect := start(raw)
	defer stopReconnect()
	defer reconnect.Body.Close()
	if reconnect.StatusCode != 200 || e.deviceCount("one") != 2 {
		t.Fatalf("reconnect counted the live stream twice: HTTP %d, active=%d", reconnect.StatusCode, e.deviceCount("one"))
	}
	stopVOD()
	<-vodDone
	if n := e.deviceCount("one"); n != 1 {
		t.Fatalf("closing VOD did not free its slot: %d", n)
	}
	if !e.reserveHLSDevice(deviceHLSLease{"one", hlsKey{2, "copy"}}, 2, time.Minute) {
		t.Fatal("freed slot could not be occupied")
	}
	app.kickDevice("one")
	for e.deviceCount("one") != 0 {
		select {
		case <-ctx.Done():
			t.Fatal("kick did not release both live slots")
		case <-time.After(time.Millisecond):
		}
	}
}
