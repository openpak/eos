package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	emit "github.com/openpak/rewards-emit"
)

const (
	beansPath       = "/beans/normal"
	hatPath         = "/hats/unlocked"
	watermelon      = "hat_bsb2_watermelon"
	watermelonPrice = 500
)

// Verified Switch 2026.18.0 EOS inventory paths (from IL2CPP metadata).
var amongSlotPaths = map[string]string{
	"hat":       "/hats/unlocked",
	"skin":      "/skins/unlocked",
	"visor":     "/visors/unlocked",
	"pet":       "/pets/unlocked",
	"nameplate": "/nameplates/unlocked",
}

type amongWallet struct {
	deployment string
	wallet     emit.Wallet
	// prices maps "<slot>:<game_ref>" to the exact Bean cost displayed by the supported client build.
	// The client sends no quoted price on redeem-currency, so only entries here may be debited.
	prices map[string]int
}

func envOrFile(key string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	if p := strings.TrimSpace(os.Getenv(key + "_FILE")); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

func defaultAmongPrices() map[string]int {
	return map[string]int{
		"hat:" + watermelon: watermelonPrice,
	}
}

func loadAmongCatalog(path string) (map[string]int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Items []struct {
			Slot        string `json:"slot"`
			GameRef     string `json:"game_ref"`
			Price       int    `json:"price"`
			Deliverable bool   `json:"deliverable"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, it := range doc.Items {
		if !it.Deliverable || it.Price <= 0 || it.GameRef == "" || amongSlotPaths[it.Slot] == "" {
			continue
		}
		out[it.Slot+":"+it.GameRef] = it.Price
	}
	return out, nil
}

func amongWalletFromEnv() amongWallet {
	w := amongWallet{
		deployment: strings.TrimSpace(os.Getenv("AMONG_US_REWARDS_DEPLOYMENT")),
		wallet:     emit.Wallet{Profile: emit.Profile{Game: "among-us", Namespace: "switch", Inventory: true, Shop: true, Redeem: true, Currency: "Beans"}, URL: strings.TrimSpace(os.Getenv("REWARDS_EVENTS_URL")), Key: envOrFile("REWARDS_EVENTS_KEY")},
		prices:     defaultAmongPrices(),
	}
	if p := strings.TrimSpace(os.Getenv("AMONG_US_REWARDS_CATALOG_FILE")); p != "" {
		cat, err := loadAmongCatalog(p)
		if err != nil {
			log.Printf("[among-us] rewards catalog load failed (%s): %v (disabling native catalog)", p, err)
			w.prices = map[string]int{}
		} else {
			w.prices = cat
			log.Printf("[among-us] loaded %d verified rewards catalog items", len(cat))
		}
	}
	return w
}

func parseAmongItemID(itemID string) (slot, ref string, ok bool) {
	for s, pfx := range amongSlotPaths {
		if rest, matched := strings.CutPrefix(itemID, pfx+"/"); matched && rest != "" && !strings.Contains(rest, "/") {
			return s, rest, true
		}
	}
	return "", "", false
}

// Only a Connect login for this deployment can resolve the player's Switch link.
// The SDK uses the access token and the title backend can use the ID token.
func (a amongWallet) subject(s *server, c map[string]any, player string) (string, bool) {
	if a.deployment == "" || str(c, "iss") != issuer || str(c, "pfdid") != a.deployment || player == "" || str(c, "sub") != player {
		return "", false
	}
	if _, ok := c["exp"].(float64); !ok {
		return "", false
	}
	act, _ := c["act"].(map[string]any)
	if str(c, "t") != "connect" && str(act, "pltfm") != "switch" {
		return "", false
	}
	return s.owner(kindPUID, player)
}

func (a amongWallet) profile(s *server, w http.ResponseWriter, r *http.Request) bool {
	parts := strings.Split(r.URL.Path, "/")
	if a.deployment == "" || len(parts) != 7 || parts[3] != a.deployment || parts[4] != "players" || parts[6] != "profile" {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	tok, err := bearer(r.Header.Get("Authorization"))
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	claims, err := s.signer.verify(tok)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	subject, ok := a.subject(s, claims, parts[5])
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	inv, err := a.wallet.InventoryFor(r.Context(), subject, "")
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	}
	contents := map[string]any{beansPath: int64(0)}
	if inv.Account != "" && !inv.Frozen {
		contents[beansPath] = min(max(inv.Balance, 0), math.MaxInt32)
		byPath := map[string][]string{}
		for _, item := range inv.Owned {
			p := amongSlotPaths[item.Slot]
			if p == "" || item.GameRef == "" {
				continue
			}
			if _, allowed := a.prices[item.Slot+":"+item.GameRef]; !allowed {
				continue
			}
			if !slices.Contains(byPath[p], item.GameRef) {
				byPath[p] = append(byPath[p], item.GameRef)
			}
		}
		for p, refs := range byPath {
			slices.Sort(refs)
			contents[p] = refs
		}
	}
	writeJSON(w, 200, map[string]any{"playerId": parts[5], "inventoryName": "profile", "prefix": "", "instance": "", "contents": contents})
	return true
}

func purchaseError(status int) (int, any) {
	return status, map[string]any{"errors": []any{map[string]any{"code": fmt.Sprint(status), "title": http.StatusText(status)}}}
}

func (a amongWallet) purchase(s *server, ctx context.Context, c map[string]any, body []byte) (int, any) {
	if a.deployment == "" {
		return purchaseError(403)
	}
	itemID := attr(body, "item_id")
	slot, ref, ok := parseAmongItemID(itemID)
	expectedPrice, known := a.prices[slot+":"+ref]
	// The client sends no quoted amount. Only sell a verified item at the
	// exact cost displayed by the supported build, even if the catalog changes.
	if !ok || !known || expectedPrice <= 0 || attr(body, "currency_type") != beansPath || attr(body, "platform") != "switch" {
		return purchaseError(400)
	}
	sub, ok := a.subject(s, c, str(c, "sub"))
	if !ok {
		return purchaseError(403)
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	snap, err := a.wallet.Offers(ctx, sub)
	if err != nil {
		return purchaseError(503)
	}
	if snap.Account == "" || snap.Frozen {
		return purchaseError(403)
	}
	for _, item := range snap.Items {
		if item.Slot != slot || item.GameRef != ref || item.Price != expectedPrice {
			continue
		}
		cost := 0
		if !item.Owned {
			if snap.Balance < int64(expectedPrice) {
				return purchaseError(409)
			}
			sum := sha256.Sum256([]byte(snap.Account + "\x00" + ref))
			receipt, err := a.wallet.Buy(ctx, sub, ref, fmt.Sprintf("au_%x", sum[:16]), expectedPrice)
			if err != nil || receipt.Receipt <= 0 {
				return purchaseError(409)
			}
			cost = expectedPrice
		}
		return 200, data("purchase", map[string]any{"item_id": itemID, "currency_type": beansPath, "platform": "switch", "item_cost": cost})
	}
	return purchaseError(409)
}
