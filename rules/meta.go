package rules

import "strings"

// Event type names (Rule Language §2, "Event types").
const (
	TTransfer       = "TRANSFER"
	TMFS            = "MFS_CASHOUT"
	TCard           = "CARD_TXN"
	TBill           = "BILL_PAY"
	TLogin          = "LOGIN"
	TPasswordReset  = "PASSWORD_RESET"
	TDeviceChange   = "DEVICE_CHANGE"
	TSIMSwap        = "SIM_SWAP"
	TBeneficiaryAdd = "BENEFICIARY_ADD"
)

func set(ts ...string) map[string]bool {
	m := make(map[string]bool, len(ts))
	for _, t := range ts {
		m[t] = true
	}
	return m
}

// Feature keys.
const (
	KeyAccount  = "account"
	KeyCustomer = "customer"
	KeyCard     = "card"
	KeyDevice   = "device"
	KeyPayee    = "payee"
)

// Desc is the meaning extracted from a spoken feature phrase. The keyword table
// defines a feature by exactly these dimensions, so the parser can recover the
// keyword by matching the descriptor instead of memorising sentence templates.
type Desc struct {
	Name   string
	Agg    string // count | sum | max | distinct | latest | minsince
	Types  map[string]bool
	Key    string
	Window int
	Inc    bool
	Filter string // "" | failed | success | big | small | newpayee
	Field  string
}

// FSpec is one row of the keyword table's feature section.
type FSpec struct {
	Name   string
	Agg    string
	Types  map[string]bool
	Key    string
	Window int
	Inc    bool
	Filter string
	Field  string
}

var (
	outs  = set(TTransfer, TMFS, TCard, TBill)
	cards = set(TCard)
	mfs   = set(TMFS)
	tr    = set(TTransfer)
	login = set(TLogin)
)

var FeatureSpecs = []*FSpec{
	{"f.agents_90m", "distinct", mfs, KeyAccount, 90, true, "", "agent_id"},
	{"f.bills_20m", "count", set(TBill), KeyAccount, 20, false, "", ""},
	{"f.card_30m", "count", cards, KeyCard, 30, false, "", ""},
	{"f.card_cnt_5m", "count", cards, KeyCard, 5, false, "", ""},
	{"f.card_count_10m", "count", cards, KeyCard, 10, false, "", ""},
	{"f.card_max_120m", "max", cards, KeyCard, 120, true, "", ""},
	{"f.card_max_30m", "max", cards, KeyCard, 30, false, "", ""},
	{"f.card_txn_15m", "count", cards, KeyCard, 15, false, "", ""},
	{"f.cash_count_60m", "count", mfs, KeyCustomer, 60, false, "", ""},
	{"f.cash_max_45m", "max", mfs, KeyAccount, 45, false, "", ""},
	{"f.cashouts_10m", "count", mfs, KeyAccount, 10, false, "", ""},
	{"f.cp_senders_30m", "distinct", tr, KeyPayee, 30, true, "", "account_id"},
	{"f.cust_amt_60m", "sum", set(TTransfer, TLogin), KeyCustomer, 60, false, "", ""},
	{"f.dev_big_60m", "count", set(TTransfer, TMFS), KeyDevice, 60, false, "big", ""},
	{"f.dev_fail_30m", "count", login, KeyDevice, 30, false, "failed", ""},
	{"f.dev_people_60m", "distinct", set(TLogin, TTransfer), KeyDevice, 60, false, "", "customer.id"},
	{"f.devices_60m", "distinct", login, KeyCustomer, 60, false, "", "device_id"},
	{"f.failed_25m", "count", login, KeyCustomer, 25, false, "failed", ""},
	{"f.failed_logins_20m", "count", login, KeyCustomer, 20, false, "failed", ""},
	{"f.failed_logins_30m", "count", login, KeyCustomer, 30, false, "failed", ""},
	{"f.failed_logins_45m", "count", login, KeyCustomer, 45, false, "failed", ""},
	{"f.failed_logins_60m", "count", login, KeyCustomer, 60, false, "failed", ""},
	{"f.last_memo", "latest", tr, KeyAccount, 0, false, "", "memo"},
	{"f.last_out_memo", "latest", set(TTransfer, TMFS), KeyAccount, 0, false, "", "memo"},
	{"f.last_reset_method", "latest", set(TPasswordReset), KeyCustomer, 0, false, "", "method"},
	{"f.mins_since_device_change", "minsince", set(TDeviceChange), KeyCustomer, 0, false, "", ""},
	{"f.mins_since_fail", "minsince", login, KeyCustomer, 0, false, "failed", ""},
	{"f.mins_since_login", "minsince", login, KeyCustomer, 0, false, "success", ""},
	{"f.mins_since_out", "minsince", outs, KeyAccount, 0, false, "", ""},
	{"f.mins_since_reset", "minsince", set(TPasswordReset), KeyCustomer, 0, false, "", ""},
	{"f.mins_since_sim_swap", "minsince", set(TSIMSwap), KeyCustomer, 0, false, "", ""},
	{"f.new_device", "latest", set(TDeviceChange), KeyCustomer, 0, false, "", "new_device_id"},
	{"f.out_cnt_60m", "count", outs, KeyAccount, 60, false, "", ""},
	{"f.out_count_10m", "count", outs, KeyAccount, 10, false, "", ""},
	{"f.out_count_15m", "count", outs, KeyAccount, 15, false, "", ""},
	{"f.out_count_20m", "count", outs, KeyAccount, 20, false, "", ""},
	{"f.out_count_25m", "count", outs, KeyAccount, 25, false, "", ""},
	{"f.out_count_30m", "count", outs, KeyAccount, 30, false, "", ""},
	{"f.out_new_sum_90m", "sum", tr, KeyAccount, 90, false, "newpayee", ""},
	{"f.out_sum_15m", "sum", outs, KeyAccount, 15, false, "", ""},
	{"f.out_sum_30m", "sum", outs, KeyAccount, 30, false, "", ""},
	{"f.out_sum_30m_inc", "sum", outs, KeyAccount, 30, true, "", ""},
	{"f.out_sum_60m", "sum", outs, KeyAccount, 60, false, "", ""},
	{"f.out_sum_90m", "sum", outs, KeyAccount, 90, false, "", ""},
	{"f.payers_60m", "distinct", tr, KeyPayee, 60, false, "", "account_id"},
	{"f.senders_15m", "distinct", tr, KeyPayee, 15, true, "", "account_id"},
	{"f.senders_to_cp_60m", "distinct", tr, KeyPayee, 60, true, "", "account_id"},
	{"f.small_card_10m", "count", cards, KeyCard, 10, false, "small", ""},
	{"f.tr_max_60m", "max", tr, KeyAccount, 60, false, "", ""},
}

var BuiltinFacts = map[string]bool{
	"account.balance":                         true,
	"txn.hour":                                true,
	"txn.geo_is_home":                         true,
	"txn.amount_pct_of_monthly_avg":           true,
	"counterparty.is_new":                     true,
	"counterparty.first_seen_days":            true,
	"counterparty.confirmed_fraud":            true,
	"counterparty.mins_since_beneficiary_add": true,
}

var featureByName = func() map[string]*FSpec {
	m := make(map[string]*FSpec, len(FeatureSpecs))
	for _, f := range FeatureSpecs {
		m[f.Name] = f
	}
	return m
}()

func Feature(name string) *FSpec { return featureByName[name] }

func sameSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// MatchFeature finds the unique keyword-table row described by d.
func MatchFeature(d Desc) *FSpec {
	var hit *FSpec
	for _, f := range FeatureSpecs {
		if f.Agg != d.Agg || f.Key != d.Key || f.Window != d.Window ||
			f.Inc != d.Inc || f.Filter != d.Filter || !sameSet(f.Types, d.Types) {
			continue
		}
		if f.Agg == "latest" && f.Field != d.Field {
			continue
		}
		if hit != nil {
			return nil // ambiguous: never guess
		}
		hit = f
	}
	return hit
}

// KnownFact reports whether name is a keyword the table defines. Unknown names
// count as missing facts, and are not echoed in the response.
func KnownFact(name string) bool {
	if strings.HasPrefix(name, "event.") {
		return true
	}
	if BuiltinFacts[name] {
		return true
	}
	return featureByName[name] != nil
}
