package telegram

import (
	"strings"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// command runs a command as Kevin in the group and returns what the bot said back.
func command(t *testing.T, bot *Bot, sender *fakeSender, text string) string {
	t.Helper()

	before := len(sender.messages)
	bot.handleMessage(message(groupChatID, kevinID, "supergroup", text))
	require.Len(t, sender.messages, before+1, "%q should be answered exactly once", text)
	return sender.lastText()
}

func TestBillsPrintsTheStickyNoteGroupedBySection(t *testing.T) {
	bot, sender := newTestBot(t)

	text := command(t, bot, sender, "/bills")

	assert.Equal(t, tgbotapi.ModeHTML, sender.messages[0].ParseMode)
	assert.Contains(t, text, "13 bills in 8 sections")
	assert.Contains(t, text, "<b>BDO</b>\n• BDO JCB CC ••5994 · Sheena BDO · due 5 next month\n"+
		"• BDO Unionpay CC ••1630 · Sheena BDO · due 5 next month\n• BDO Home Loan · Sheena BDO · due 25")
	assert.Contains(t, text, "• Unionbank Mastercard CC ••2943 · Kevin · due 28")
	assert.Contains(t, text, "• PSBank Car Loan · Sheena PSBank · due 19")
	assert.Contains(t, text, "• Internet PLDT · → RCBC Visa Airmiles · due 5")
	assert.NotContains(t, text, "BPI Wealth Builder", "the investments have left the list")
}

func TestBillsListsSectionsInDisplayOrder(t *testing.T) {
	bot, sender := newTestBot(t)

	text := command(t, bot, sender, "/bills")

	order := []string{
		"<b>UnionBank</b>", "<b>BDO</b>", "<b>RCBC</b>", "<b>BPI</b>", "<b>HSBC</b>",
		"<b>PSBank</b>", "<b>Bahay</b>", "<b>Utilities</b>",
	}
	at := 0
	for _, heading := range order {
		found := indexAfter(text, heading, at)
		require.GreaterOrEqual(t, found, 0, "%s should appear after the section before it", heading)
		at = found
	}
}

func TestBillsAddPutsABillOnTheList(t *testing.T) {
	bot, sender := newTestBot(t)

	added := command(t, bot, sender, "/bills add Netflix | Utilities | kevin")

	assert.Contains(t, added, "Added <b>Netflix</b> · Kevin, under <b>Utilities</b>.")
	assert.Contains(t, command(t, bot, sender, "/bills"), "• Netflix · Kevin")
	assert.Contains(t, command(t, bot, sender, "/bills"), "14 bills in 8 sections")
}

func TestBillsAddChargedToACardNamesTheCard(t *testing.T) {
	bot, sender := newTestBot(t)

	added := command(t, bot, sender, "/bills add Spotify | Utilities | card | RCBC Visa Airmiles")

	assert.Contains(t, added, "Added <b>Spotify</b> · → RCBC Visa Airmiles")
	assert.Contains(t, command(t, bot, sender, "/bills"), "• Spotify · → RCBC Visa Airmiles")
}

func TestBillsAddAcceptsChannelsAsAPersonWritesThem(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{"spoken", "/bills add A | Utilities | Sheena BDO", "· Sheena BDO"},
		{"bank alone", "/bills add B | Utilities | bpi", "· Sheena BPI"},
		{"stored value", "/bills add C | Utilities | sheena_psbank", "· Sheena PSBank"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bot, sender := newTestBot(t)

			assert.Contains(t, command(t, bot, sender, tt.command), tt.want)
		})
	}
}

func TestBillsAddRefusals(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    string
	}{
		{"a name already taken", "/bills add water | Utilities | kevin", "⚠️ There is already a bill"},
		{"an unknown section", "/bills add Netflix | Streaming | kevin", "⚠️ There is no section with that name: Streaming"},
		{"an unknown channel", "/bills add Netflix | Utilities | venmo", "is not a payment channel"},
		{"too few fields", "/bills add Netflix | Utilities", "separated by |"},
		{"too many fields", "/bills add A | B | kevin | C | D", "separated by |"},
		{"a card with no card named", "/bills add Netflix | Utilities | card", "⚠️ A bill charged to a card needs the card"},
		{"a card name where none belongs", "/bills add N | Utilities | kevin | BPI Visa CC", "⚠️ Only a bill charged to a card"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bot, sender := newTestBot(t)

			assert.Contains(t, command(t, bot, sender, tt.command), tt.want)
			assert.Contains(t, command(t, bot, sender, "/bills"), "13 bills",
				"a refused bill must not reach the list")
		})
	}
}

func TestBillsSectionAppendsAHeading(t *testing.T) {
	bot, sender := newTestBot(t)

	added := command(t, bot, sender, "/bills section Subscriptions")
	assert.Contains(t, added, "Added section <b>Subscriptions</b>")

	assert.NotContains(t, command(t, bot, sender, "/bills"), "Subscriptions",
		"an empty section is not a heading worth printing")

	command(t, bot, sender, "/bills add Netflix | Subscriptions | kevin")
	text := command(t, bot, sender, "/bills")
	assert.Contains(t, text, "<b>Subscriptions</b>\n• Netflix · Kevin")
	assert.Contains(t, text, "14 bills in 9 sections")
}

func TestBillsSectionRefusesADuplicate(t *testing.T) {
	bot, sender := newTestBot(t)

	assert.Contains(t, command(t, bot, sender, "/bills section utilities"), "⚠️ There is already a section")
}

func TestBillsShowsUsageForAnythingElse(t *testing.T) {
	bot, sender := newTestBot(t)

	for _, typed := range []string{"/bills wat", "/bills add", "/bills section"} {
		assert.Contains(t, command(t, bot, sender, typed), "/bills add", "command %q", typed)
	}
}

func TestBillsEscapesNamesSoTheyCannotBreakTheMarkup(t *testing.T) {
	bot, sender := newTestBot(t)

	command(t, bot, sender, "/bills add <b>Netflix</b> & co | Utilities | kevin")
	text := command(t, bot, sender, "/bills")

	assert.Contains(t, text, "• &lt;b&gt;Netflix&lt;/b&gt; &amp; co · Kevin")
}

// indexAfter reports where needle next appears in haystack at or after from, or -1.
func indexAfter(haystack, needle string, from int) int {
	if from >= len(haystack) {
		return -1
	}
	found := strings.Index(haystack[from:], needle)
	if found < 0 {
		return -1
	}
	return from + found
}
