// Package domain holds the household's vocabulary and rules, and knows nothing about
// HTTP, SQLite or any other machinery. Everything here is pure, which is what makes
// the rules cheap to test and safe to reason about.
package domain

// Channel is who pays a Bill and out of which account. It decides whether a Bill can be
// Funded, which Transfer it counts toward, and whether its amount is already inside a
// card's balance.
type Channel string

const (
	KevinDirect   Channel = "kevin_direct"
	SheenaBDO     Channel = "sheena_bdo"
	SheenaBPI     Channel = "sheena_bpi"
	SheenaPSBank  Channel = "sheena_psbank"
	ChargedToCard Channel = "charged_to_card"
)

// Channels lists every Payment Channel, in the order the app shows them.
func Channels() []Channel {
	return []Channel{KevinDirect, SheenaBDO, SheenaBPI, SheenaPSBank, ChargedToCard}
}

// Valid reports whether c is one of the five Payment Channels. The database enforces the
// same set, so this exists to refuse bad input before it reaches a constraint error.
func (c Channel) Valid() bool {
	switch c {
	case KevinDirect, SheenaBDO, SheenaBPI, SheenaPSBank, ChargedToCard:
		return true
	}
	return false
}

// IsSheena reports whether the Channel is one of Sheena's accounts. Those are the only
// Channels a Transfer funds, and so the only ones whose Payables can be Funded.
func (c Channel) IsSheena() bool {
	return c == SheenaBDO || c == SheenaBPI || c == SheenaPSBank
}

// RequiresCard reports whether the Channel needs the name of the card the Bill lands on.
// The schema states the same rule as a CHECK, in both directions.
func (c Channel) RequiresCard() bool {
	return c == ChargedToCard
}

// Label is how a Channel is written.
func (c Channel) Label() string {
	switch c {
	case KevinDirect:
		return "Kevin"
	case SheenaBDO:
		return "Sheena BDO"
	case SheenaBPI:
		return "Sheena BPI"
	case SheenaPSBank:
		return "Sheena PSBank"
	case ChargedToCard:
		return "Charged to card"
	}
	return string(c)
}
