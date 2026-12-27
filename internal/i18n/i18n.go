package i18n

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	EN = "en"
	ES = "es"
)

var catalogs = map[string]map[string]string{
	EN: messagesEN,
	ES: messagesES,
}

// Normalize maps a language setting to a supported language code ("en" or "es"),
// returning "" for "auto" or unknown values.
func Normalize(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "auto" {
		return ""
	}
	if s == EN || strings.HasPrefix(s, "en-") || strings.HasPrefix(s, "en_") {
		return EN
	}
	if s == ES || strings.HasPrefix(s, "es-") || strings.HasPrefix(s, "es_") {
		return ES
	}
	return ""
}

// Resolve picks the active language from the saved preference and the browser's Accept-Language header.
func Resolve(preferred, acceptLanguage string) string {
	if lang := Normalize(preferred); lang != "" {
		return lang
	}
	if lang := fromAcceptLanguage(acceptLanguage); lang != "" {
		return lang
	}
	return EN
}

func fromAcceptLanguage(header string) string {
	bestLang := ""
	bestQ := -1.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag := part
		q := 1.0
		if semi := strings.IndexByte(part, ';'); semi >= 0 {
			tag = strings.TrimSpace(part[:semi])
			params := strings.TrimSpace(part[semi+1:])
			for _, p := range strings.Split(params, ";") {
				p = strings.TrimSpace(p)
				if strings.HasPrefix(p, "q=") {
					if parsed, err := strconv.ParseFloat(strings.TrimPrefix(p, "q="), 64); err == nil {
						q = parsed
					}
				}
			}
		}
		if q <= 0 {
			continue
		}
		lang := Normalize(tag)
		if lang != "" && q > bestQ {
			bestLang = lang
			bestQ = q
		}
	}
	return bestLang
}

// T looks up a message key in lang (falling back to English, then the raw key).
func T(lang, key string, args ...any) string {
	cat, ok := catalogs[lang]
	if !ok {
		cat = messagesEN
	}
	msg, ok := cat[key]
	if !ok {
		msg, ok = messagesEN[key]
		if !ok {
			msg = key
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}

// Weekday returns the localized weekday name.
func Weekday(lang string, wd time.Weekday) string {
	key := "weekday." + strings.ToLower(wd.String())
	return T(lang, key)
}

// TxType returns a readable label for a stock ledger transaction type.
func TxType(lang, txType string) string {
	key := "tx." + strings.ToLower(strings.TrimSpace(txType))
	if cat, ok := catalogs[lang]; ok {
		if v, exists := cat[key]; exists {
			return v
		}
	}
	if v, exists := messagesEN[key]; exists {
		return v
	}
	return txType
}

// ClientStrings returns the subset of strings needed by browser scripts.
func ClientStrings(lang string) map[string]string {
	keys := []string{
		"js.added_to_pantry",
		"js.too_much",
		"js.wasted",
		"js.searching",
		"js.list_result",
		"js.already_covered",
		"js.open_list",
		"js.freeform",
		"js.scan_checking",
		"js.scan_failed",
		"js.cam_permission_denied",
		"js.pantry_empty_match",
		"js.already_listed",
		"js.sync_failed",
		"js.undo_stock",
		"js.stock_undone",
		"js.stocked_items_one",
		"js.added_low_stock_one",
		"js.cleared_checked_one",
		"js.cooked_recipe_one",
		"js.offline_synced_one",
		"js.offline_syncing_one",
		"js.offline_active_one",
		"js.undo",
		"js.action_undone",
		"js.undo_failed",
		"js.consumed",
		"js.opened",
		"js.cooked_recipe",
		"js.added_missing_recipe",
		"js.added_low_stock",
		"js.stocked_items",
		"js.cleared_checked",
		"js.meal_cooked",
		"js.meal_removed",
		"js.added_meal_missing",
		"js.key_revoked",
		"js.key_created",
		"js.saved",
		"js.search_prompt",
		"js.no_matches",
		"js.badge_product",
		"js.badge_recipe",
		"js.badge_barcode",
		"js.os_dark",
		"js.os_light",
		"js.wakelock_failed",
		"js.scan_unknown_checking",
		"js.scan_off_match",
		"js.scan_create_with_barcode",
		"js.scan_no_match",
		"js.scan_create_manually",
		"js.scan_code",
		"js.scan_open_product",
		"js.scan_recorded",
		"js.scan_inspect",
		"js.cam_unsupported",
		"js.cam_insecure",
		"js.search_error",
		"js.cam_ready",
		"js.cam_unavailable",
		"js.cam_stopped",
		"js.live_connected",
		"js.offline_active",
		"js.offline_syncing",
		"js.offline_synced",
		"js.item_fallback",
		"js.mode_purchase",
		"js.mode_consume",
		"js.mode_open",
		"js.decrease",
		"js.increase",
		"js.pick_product",
		"js.copy_manual",
		"js.copied",
		"js.edit_conflict",
		"js.reconnect",
		"js.picker_add",
		"js.picker_count",
		"js.picker_empty",
		"js.shop_added_more",
		"js.shop_retry",
		"js.shop_refresh",
		"js.shop_added",
		"js.change_saved",
		"js.stock_needed",
		"js.close",
		"js.saved_refresh",
		"js.scan_clear",
		"auth.show",
		"auth.hide",
		"auth.show_password",
		"auth.hide_password",
		"product.barcode_removed",
		"cook.recipe_deleted",
		"cook.ingredient_removed",
	}
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = T(lang, k)
	}
	return out
}
