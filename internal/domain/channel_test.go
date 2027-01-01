package domain_test

import (
	"testing"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelsCoverTheEnum(t *testing.T) {
	channels := domain.Channels()

	require.Len(t, channels, 5)
	for _, c := range channels {
		assert.True(t, c.Valid(), "%s should be a valid channel", c)
	}
	assert.False(t, domain.Channel("venmo").Valid())
	assert.False(t, domain.Channel("").Valid())
}

func TestOnlySheenaChannelsCanBeFunded(t *testing.T) {
	funded := map[domain.Channel]bool{
		domain.KevinDirect:   false,
		domain.SheenaBDO:     true,
		domain.SheenaBPI:     true,
		domain.SheenaPSBank:  true,
		domain.ChargedToCard: false,
	}
	for channel, want := range funded {
		assert.Equal(t, want, channel.IsSheena(), "channel %s", channel)
	}
}

func TestOnlyChargedToCardRequiresACard(t *testing.T) {
	for _, c := range domain.Channels() {
		assert.Equal(t, c == domain.ChargedToCard, c.RequiresCard(), "channel %s", c)
	}
}

func TestChannelLabel(t *testing.T) {
	assert.Equal(t, "Kevin", domain.KevinDirect.Label())
	assert.Equal(t, "Sheena BDO", domain.SheenaBDO.Label())
	assert.Equal(t, "Sheena PSBank", domain.SheenaPSBank.Label(), "psbank keeps its capitals")
	assert.Equal(t, "Charged to card", domain.ChargedToCard.Label())
}
