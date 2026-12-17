package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"net/http"
	"os"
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

type amongWallet struct {
	deployment string
	wallet     emit.Wallet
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

func amongWalletFromEnv() amongWallet {
	return amongWallet{
		deployment: strings.TrimSpace(os.Getenv("AMONG_US_REWARDS_DEPLOYMENT")),
		wallet:     emit.Wallet{Profile: emit.Profile{Game: "among-us", Namespace: "switch", Inventory: true, Shop: true, Redeem: true, Currency: "Beans"}, URL: strings.TrimSpace(os.Getenv("REWARDS_EVENTS_URL")), Key: envOrFile("REWARDS_EVENTS_KEY")},
	}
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
		for _, item := range inv.Owned {
			if item.Slot == "hat" && item.GameRef == watermelon {
				contents[hatPath] = []string{watermelon}
			}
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
	// The client sends no quoted amount. Only sell a verified item at the
	// exact cost displayed by the supported build, even if the catalog changes.
	if attr(body, "item_id") != hatPath+"/"+watermelon || attr(body, "currency_type") != beansPath || attr(body, "platform") != "switch" {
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
		if item.Slot != "hat" || item.GameRef != watermelon || item.Price != watermelonPrice {
			continue
		}
		cost := 0
		if !item.Owned {
			if snap.Balance < watermelonPrice {
				return purchaseError(409)
			}
			sum := sha256.Sum256([]byte(snap.Account + "\x00" + watermelon))
			receipt, err := a.wallet.Buy(ctx, sub, watermelon, fmt.Sprintf("au_%x", sum[:16]), watermelonPrice)
			if err != nil || receipt.Receipt <= 0 {
				return purchaseError(409)
			}
			cost = watermelonPrice
		}
		return 200, data("purchase", map[string]any{"item_id": hatPath + "/" + watermelon, "currency_type": beansPath, "platform": "switch", "item_cost": cost})
	}
	return purchaseError(409)
}
