package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/ztest"
)

func TestLoaderDoesNotDisableWebSocketOnNonUpgrade(t *testing.T) {
	origSupport := supportWebsocket.Load()
	origFail := websocketFail.Load()
	t.Cleanup(func() {
		supportWebsocket.Store(origSupport)
		websocketFail.Store(origFail)
	})
	supportWebsocket.Store(true)
	websocketFail.Store(0)

	ctx := gctest.DB(t)
	router := newBackend(ctx)

	id := zint.Uint128{0, 1}.String()
	for range 5 {
		r, rr := newTest(ctx, "GET", "/loader?id="+id, nil)
		r.Header.Set("Sec-Websocket-Version", "13")
		login(t, r)
		router.ServeHTTP(rr, r)
		ztest.Code(t, rr, 400)
	}

	if !supportWebsocket.Load() {
		t.Fatal("non-upgrade HTTP requests must not disable WebSocket support globally")
	}
}

func TestLoaderPersistentConnectionAndCleanup(t *testing.T) {
	ctx := gctest.DB(t)
	id := zint.Uint128{1, 42}
	t.Cleanup(func() { loader.unregister(id) })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		loader.connect(r.WithContext(ctx), id, conn)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	dial := func() *websocket.Conn {
		t.Helper()
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		return c
	}

	client1 := dial()
	req, _ := newTest(ctx, "GET", "/", nil)

	// Wait until server registers client1.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if c, ok := loader.conns.Get(id); ok && c != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("loader connection not registered")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Simulate initial widget send and subsequent reload_dashboard send.
	for _, want := range []string{"first", "second"} {
		loader.sendJSON(req, id, map[string]any{"msg": want})
		client1.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, err := client1.ReadMessage()
		if err != nil {
			t.Fatalf("read %s: %v", want, err)
		}
		if !strings.Contains(string(data), want) {
			t.Fatalf("got %s, want %q", data, want)
		}
	}

	// Reconnecting with the same id replaces client1; the server must close
	// client1 promptly without deleting client2 from loader.conns.
	origClient, ok := loader.conns.Get(id)
	if !ok || origClient == nil {
		t.Fatal("expected client1 in loader.conns")
	}
	client2 := dial()
	defer client2.Close()
	deadline = time.Now().Add(2 * time.Second)
	for {
		if c, ok := loader.conns.Get(id); ok && c != nil && c != origClient {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second loader connection not registered")
		}
		time.Sleep(10 * time.Millisecond)
	}

	client1.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := client1.ReadMessage(); err == nil {
		t.Fatal("expected replaced connection client1 to be closed by server")
	}
	client1.Close()

	time.Sleep(50 * time.Millisecond)
	if c, ok := loader.conns.Get(id); !ok || c == nil || c == origClient {
		t.Fatal("closing replaced connection deleted or corrupted new connection")
	}
	loader.sendJSON(req, id, map[string]any{"msg": "after-replace"})
	client2.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := client2.ReadMessage()
	if err != nil {
		t.Fatalf("read after-replace on client2: %v", err)
	}
	if !strings.Contains(string(data), "after-replace") {
		t.Fatalf("got %s, want %q", data, "after-replace")
	}

	// Closing the active client removes the entry via the read pump.
	client2.Close()
	deadline = time.Now().Add(2 * time.Second)
	for {
		if _, ok := loader.conns.Get(id); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("closed connection was not evicted from loader.conns")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
