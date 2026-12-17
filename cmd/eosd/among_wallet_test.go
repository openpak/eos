package main

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	emit "github.com/openpak/rewards-emit"
)

func TestAmongWalletProfile(t *testing.T) {
	const (
		dep    = "dep-among-us"
		puid   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baasID = "1122334455667788"
		key    = "secret-events-key"
	)

	var (
		status  atomic.Int32
		payload atomic.Value
	)
	status.Store(200)
	payload.Store(map[string]any{
		"account": "acct-1",
		"balance": int64(750),
		"frozen":  false,
		"owned": []map[string]any{
			{"game_ref": watermelon, "slot": "hat"},
			{"game_ref": "other_hat", "slot": "hat"},
		},
	})

	rw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Key") != key {
			w.WriteHeader(401)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/internal/v1/adapter/inventory" {
			t.Errorf("unexpected rewards request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		q := r.URL.Query()
		if q.Get("namespace") != "switch" || q.Get("game") != "among-us" || q.Get("subject") != baasID {
			t.Errorf("unexpected query: %v", q)
		}
		w.WriteHeader(int(status.Load()))
		_ = json.NewEncoder(w).Encode(payload.Load())
	}))
	defer rw.Close()

	s := testServer(t)
	s.rememberOwner(puid, baasID)
	s.among = amongWallet{
		deployment: dep,
		prices:     defaultAmongPrices(),
		wallet: emit.Wallet{
			Profile: emit.Profile{Game: "among-us", Namespace: "switch", Inventory: true, Shop: true, Redeem: true, Currency: "Beans"},
			URL:     rw.URL,
			Key:     key,
		},
	}

	exp := time.Now().Add(time.Hour).Unix()
	connectTok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "t": "connect", "exp": exp})
	idTok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "act": map[string]any{"pltfm": "switch"}, "exp": exp})
	noExpTok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "t": "connect"})
	wrongDepTok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": "other", "t": "connect", "exp": exp})
	wrongSubTok := s.signer.sign(map[string]any{"iss": issuer, "sub": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "pfdid": dep, "t": "connect", "exp": exp})
	wrongIssTok := s.signer.sign(map[string]any{"iss": "https://other.example", "sub": puid, "pfdid": dep, "t": "connect", "exp": exp})
	deviceTok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "t": "device", "exp": exp})

	get := func(path, tok string) *httptest.ResponseRecorder {
		hdr := map[string]string{}
		if tok != "" {
			hdr["Authorization"] = "Bearer " + tok
		}
		return do(s, http.MethodGet, "https://api.epicgames.dev"+path, "", hdr)
	}

	profilePath := "/inventory/v2/" + dep + "/players/" + puid + "/profile"

	// Valid connect access token and switch ID token.
	for _, tok := range []string{connectTok, idTok} {
		rec := get(profilePath, tok)
		if rec.Code != 200 {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("Cache-Control=%q, want no-store", cc)
		}
		var out struct {
			PlayerID      string         `json:"playerId"`
			InventoryName string         `json:"inventoryName"`
			Contents      map[string]any `json:"contents"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.PlayerID != puid || out.InventoryName != "profile" {
			t.Fatalf("unexpected envelope: %+v", out)
		}
		if out.Contents[beansPath] != float64(750) {
			t.Fatalf("beans=%v, want 750", out.Contents[beansPath])
		}
		hats, _ := out.Contents[hatPath].([]any)
		if len(hats) != 1 || hats[0] != watermelon {
			t.Fatalf("hats=%v, want [%s]", hats, watermelon)
		}
	}

	// Auth and claim rejections.
	if rec := get(profilePath, ""); rec.Code != 401 {
		t.Fatalf("missing token: %d, want 401", rec.Code)
	}
	if rec := get(profilePath, "not-a-jwt"); rec.Code != 401 {
		t.Fatalf("bad token: %d, want 401", rec.Code)
	}
	for name, tok := range map[string]string{
		"no-exp":    noExpTok,
		"wrong-dep": wrongDepTok,
		"wrong-sub": wrongSubTok,
		"wrong-iss": wrongIssTok,
		"device":    deviceTok,
	} {
		if rec := get(profilePath, tok); rec.Code != 403 {
			t.Fatalf("%s: %d, want 403", name, rec.Code)
		}
	}

	// Wrong deployment in path does not match profile handler (falls through).
	if rec := get("/inventory/v2/other/players/"+puid+"/profile", connectTok); rec.Code == 200 {
		t.Fatalf("wrong deployment path should not return 200")
	}

	// Frozen account gets zero beans and no unlocked hats.
	payload.Store(map[string]any{
		"account": "acct-1",
		"balance": int64(999),
		"frozen":  true,
		"owned":   []map[string]any{{"game_ref": watermelon, "slot": "hat"}},
	})
	rec := get(profilePath, connectTok)
	if rec.Code != 200 {
		t.Fatalf("frozen: %d", rec.Code)
	}
	var frozenOut struct {
		Contents map[string]any `json:"contents"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &frozenOut)
	if frozenOut.Contents[beansPath] != float64(0) {
		t.Fatalf("frozen beans=%v, want 0", frozenOut.Contents[beansPath])
	}
	if _, ok := frozenOut.Contents[hatPath]; ok {
		t.Fatalf("frozen account should not receive hats: %v", frozenOut.Contents[hatPath])
	}

	// Unlinked Rewards account gets zero beans.
	payload.Store(map[string]any{"account": "", "balance": int64(500)})
	rec = get(profilePath, connectTok)
	if rec.Code != 200 {
		t.Fatalf("unlinked rewards: %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &frozenOut)
	if frozenOut.Contents[beansPath] != float64(0) {
		t.Fatalf("unlinked beans=%v, want 0", frozenOut.Contents[beansPath])
	}

	// Balance clamps to MaxInt32.
	payload.Store(map[string]any{"account": "acct-1", "balance": int64(math.MaxInt32) + 999})
	rec = get(profilePath, connectTok)
	_ = json.Unmarshal(rec.Body.Bytes(), &frozenOut)
	if frozenOut.Contents[beansPath] != float64(math.MaxInt32) {
		t.Fatalf("clamped beans=%v, want %d", frozenOut.Contents[beansPath], math.MaxInt32)
	}

	// Rewards outage returns 503.
	status.Store(500)
	if rec := get(profilePath, connectTok); rec.Code != 503 {
		t.Fatalf("outage: %d, want 503", rec.Code)
	}
}

func TestAmongWalletPurchase(t *testing.T) {
	const (
		dep    = "dep-among-us"
		puid   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		baasID = "1122334455667788"
		key    = "secret-events-key"
	)

	var (
		offerPrice   atomic.Int64
		offerBalance atomic.Int64
		offerOwned   atomic.Bool
		offerFrozen  atomic.Bool
		offerStatus  atomic.Int32
		redeemStatus atomic.Int32
		redeemCalls  atomic.Int32
		lastTransID  atomic.Value
	)
	offerPrice.Store(watermelonPrice)
	offerBalance.Store(1000)
	offerStatus.Store(200)
	redeemStatus.Store(200)
	lastTransID.Store("")

	rw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/adapter/shop":
			w.WriteHeader(int(offerStatus.Load()))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"account": "acct-1",
				"balance": offerBalance.Load(),
				"frozen":  offerFrozen.Load(),
				"items": []map[string]any{{
					"game_ref": watermelon,
					"slot":     "hat",
					"price":    offerPrice.Load(),
					"owned":    offerOwned.Load(),
				}},
			})
		case "/internal/v1/adapter/redeem":
			redeemCalls.Add(1)
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["game_ref"] != watermelon || req["expected_price"] != float64(watermelonPrice) || req["subject"] != baasID {
				t.Errorf("unexpected redeem body: %v", req)
			}
			lastTransID.Store(str(req, "trans_id"))
			w.WriteHeader(int(redeemStatus.Load()))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"account": "acct-1",
				"balance": offerBalance.Load() - watermelonPrice,
				"receipt": int64(42),
			})
		default:
			w.WriteHeader(404)
		}
	}))
	defer rw.Close()

	s := testServer(t)
	s.rememberOwner(puid, baasID)
	exp := time.Now().Add(time.Hour).Unix()
	tok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "t": "connect", "exp": exp})

	validBody := `{"data":{"type":"redeem","attributes":{"item_id":"/hats/unlocked/hat_bsb2_watermelon","currency_type":"/beans/normal","platform":"switch"}}}`
	post := func(body string) *httptest.ResponseRecorder {
		return do(s, http.MethodPost, "https://backend.innersloth.com/api/user/redeem-currency", body, map[string]string{"Authorization": "Bearer " + tok})
	}

	// Disabled by default: fails closed with 403.
	if rec := post(validBody); rec.Code != 403 {
		t.Fatalf("disabled: %d, want 403", rec.Code)
	}
	if redeemCalls.Load() != 0 {
		t.Fatalf("disabled called redeem")
	}

	s.among = amongWallet{
		deployment: dep,
		prices:     defaultAmongPrices(),
		wallet: emit.Wallet{
			Profile: emit.Profile{Game: "among-us", Namespace: "switch", Inventory: true, Shop: true, Redeem: true, Currency: "Beans"},
			URL:     rw.URL,
			Key:     key,
		},
	}

	// Unsupported item/currency/platform -> 400.
	if rec := post(`{"data":{"attributes":{"item_id":"/hats/unlocked/other","currency_type":"/beans/normal","platform":"switch"}}}`); rec.Code != 400 {
		t.Fatalf("bad item: %d, want 400", rec.Code)
	}
	if rec := post(`{"data":{"attributes":{"item_id":"/hats/unlocked/hat_bsb2_watermelon","currency_type":"/stars/normal","platform":"switch"}}}`); rec.Code != 400 {
		t.Fatalf("bad currency: %d, want 400", rec.Code)
	}

	// Price mismatch -> 409, no debit.
	offerPrice.Store(400)
	if rec := post(validBody); rec.Code != 409 || redeemCalls.Load() != 0 {
		t.Fatalf("price mismatch: code=%d calls=%d", rec.Code, redeemCalls.Load())
	}
	offerPrice.Store(watermelonPrice)

	// Insufficient balance -> 409, no debit.
	offerBalance.Store(499)
	if rec := post(validBody); rec.Code != 409 || redeemCalls.Load() != 0 {
		t.Fatalf("insufficient: code=%d calls=%d", rec.Code, redeemCalls.Load())
	}
	offerBalance.Store(1000)

	// Frozen account -> 403, no debit.
	offerFrozen.Store(true)
	if rec := post(validBody); rec.Code != 403 || redeemCalls.Load() != 0 {
		t.Fatalf("frozen: code=%d calls=%d", rec.Code, redeemCalls.Load())
	}
	offerFrozen.Store(false)

	// Valid purchase -> 200 with item_cost 500 and deterministic trans_id.
	rec := post(validBody)
	if rec.Code != 200 {
		t.Fatalf("purchase: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Data struct {
			Attributes map[string]any `json:"attributes"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Data.Attributes["item_cost"] != float64(watermelonPrice) {
		t.Fatalf("item_cost=%v, want %d", out.Data.Attributes["item_cost"], watermelonPrice)
	}
	if redeemCalls.Load() != 1 || lastTransID.Load().(string) == "" {
		t.Fatalf("expected 1 redeem call with trans_id, got calls=%d id=%q", redeemCalls.Load(), lastTransID.Load())
	}

	// Already owned -> 200 with item_cost 0, no extra redeem call.
	offerOwned.Store(true)
	rec = post(validBody)
	if rec.Code != 200 {
		t.Fatalf("owned retry: %d %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Data.Attributes["item_cost"] != float64(0) {
		t.Fatalf("owned item_cost=%v, want 0", out.Data.Attributes["item_cost"])
	}
	if redeemCalls.Load() != 1 {
		t.Fatalf("owned retry called redeem again")
	}
	offerOwned.Store(false)

	// Redeem failure -> 409.
	redeemStatus.Store(409)
	if rec := post(validBody); rec.Code != 409 {
		t.Fatalf("redeem fail: %d, want 409", rec.Code)
	}
	redeemStatus.Store(200)

	// Offers outage -> 503.
	offerStatus.Store(500)
	if rec := post(validBody); rec.Code != 503 {
		t.Fatalf("offers outage: %d, want 503", rec.Code)
	}
}

func TestAmongWalletKeyFile(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "rw.key")
	if err := os.WriteFile(keyPath, []byte("file-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMONG_US_REWARDS_DEPLOYMENT", "dep-1")
	t.Setenv("REWARDS_EVENTS_URL", "http://rewards:20180")
	t.Setenv("REWARDS_EVENTS_KEY", "")
	t.Setenv("REWARDS_EVENTS_KEY_FILE", keyPath)

	w := amongWalletFromEnv()
	if w.deployment != "dep-1" || w.wallet.URL != "http://rewards:20180" || w.wallet.Key != "file-secret" || w.prices["hat:"+watermelon] != watermelonPrice {
		t.Fatalf("unexpected wallet from env: %+v", w)
	}
}

func TestAmongWalletMultiSlotCatalog(t *testing.T) {
	dir := t.TempDir()
	catPath := filepath.Join(dir, "catalog.json")
	catJSON := `{"catalog_rev":"switch-2026.18.0","items":[
		{"slot":"hat","game_ref":"hat_a","price":150,"deliverable":true},
		{"slot":"visor","game_ref":"visor_b","price":300,"deliverable":true},
		{"slot":"skin","game_ref":"skin_c","price":1500,"deliverable":false},
		{"slot":"unknown","game_ref":"x","price":100,"deliverable":true}
	]}`
	if err := os.WriteFile(catPath, []byte(catJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	prices, err := loadAmongCatalog(catPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(prices) != 2 || prices["hat:hat_a"] != 150 || prices["visor:visor_b"] != 300 {
		t.Fatalf("unexpected prices: %v", prices)
	}
	if _, ok := prices["skin:skin_c"]; ok {
		t.Fatal("undeliverable item should be excluded")
	}

	const (
		dep    = "dep-au"
		puid   = "cccccccccccccccccccccccccccccccc"
		baasID = "9988776655443322"
	)
	rw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"account": "acct-2",
			"balance": int64(400),
			"owned": []map[string]any{
				{"slot": "visor", "game_ref": "visor_b"},
				{"slot": "hat", "game_ref": "hat_a"},
				{"slot": "hat", "game_ref": "unlisted"},
			},
		})
	}))
	defer rw.Close()

	s := testServer(t)
	s.rememberOwner(puid, baasID)
	s.among = amongWallet{
		deployment: dep,
		prices:     prices,
		wallet:     emit.Wallet{Profile: emit.Profile{Game: "among-us", Namespace: "switch", Inventory: true}, URL: rw.URL, Key: "k"},
	}
	tok := s.signer.sign(map[string]any{"iss": issuer, "sub": puid, "pfdid": dep, "t": "connect", "exp": time.Now().Add(time.Hour).Unix()})
	rec := do(s, http.MethodGet, "https://api.epicgames.dev/inventory/v2/"+dep+"/players/"+puid+"/profile", "", map[string]string{"Authorization": "Bearer " + tok})
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	var out struct {
		Contents map[string]any `json:"contents"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if hats, _ := out.Contents["/hats/unlocked"].([]any); len(hats) != 1 || hats[0] != "hat_a" {
		t.Fatalf("hats=%v", hats)
	}
	if visors, _ := out.Contents["/visors/unlocked"].([]any); len(visors) != 1 || visors[0] != "visor_b" {
		t.Fatalf("visors=%v", visors)
	}
}
