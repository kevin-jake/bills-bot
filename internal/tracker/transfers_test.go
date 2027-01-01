package tracker_test

import (
	"testing"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statuses maps each Bill in snap to its Payable's status.
func statuses(snap domain.Snapshot) map[string]domain.Status {
	found := map[string]domain.Status{}
	for _, p := range snap.Payables {
		found[p.BillName] = p.Status
	}
	return found
}

func TestRecordTransferFundsOnlyTheDuePayablesOnItsChannel(t *testing.T) {
	tr, db := newTracker(t)
	homeLoan := payableNamed(t, tr, "BDO Home Loan")
	unionpay := payableNamed(t, tr, "BDO Unionpay CC")
	_, err := tr.SetAmount(kevin, unionpay.ID, 0)
	require.NoError(t, err)

	require.NoError(t, tr.RecordTransfer(kevin, homeLoan.CycleID, domain.SheenaBDO, 2000000))

	snap := current(t, tr)
	require.Len(t, snap.Transfers, 1)
	assert.Equal(t, int64(2000000), snap.Transfers[0].SentCents)
	assert.Equal(t, int64(111), snap.Transfers[0].SentBy)

	got := statuses(snap)
	assert.Equal(t, domain.StatusFunded, got["BDO Home Loan"])
	assert.Equal(t, domain.StatusFunded, got["BDO JCB CC"], "an unknown amount is funded too")
	assert.Equal(t, domain.StatusPaid, got["BDO Unionpay CC"])
	assert.Equal(t, domain.StatusDue, got["RCBC JCB CC"], "another channel is untouched")

	var funds int64
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM events WHERE action = 'transfer.fund' AND transfer_id = ?",
		snap.Transfers[0].ID).Scan(&funds).Error)
	assert.Equal(t, int64(2), funds, "an event for each bill funded")
}

func TestRecordingATransferAgainReplacesTheAmount(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "PSBank Car Loan")
	require.NoError(t, tr.RecordTransfer(kevin, p.CycleID, domain.SheenaPSBank, 2000000))
	first := current(t, tr).Transfers[0]

	require.NoError(t, tr.RecordTransfer(sheena, p.CycleID, domain.SheenaPSBank, 2451500))

	transfers := current(t, tr).Transfers
	require.Len(t, transfers, 1, "still one transfer per channel")
	assert.Equal(t, first.ID, transfers[0].ID)
	assert.Equal(t, int64(2451500), transfers[0].SentCents)

	event := lastEvent(t, db)
	assert.Equal(t, "transfer.record", event.Action, "nothing was left due, so nothing was funded")
	assert.Contains(t, event.BeforeJSON, "2000000")
}

func TestUndoTransferPutsFundedBackToDueAndLeavesPaidAlone(t *testing.T) {
	tr, db := newTracker(t)
	homeLoan := payableNamed(t, tr, "BDO Home Loan")
	_, err := tr.SetAmount(kevin, homeLoan.ID, 1234567)
	require.NoError(t, err)
	require.NoError(t, tr.RecordTransfer(kevin, homeLoan.CycleID, domain.SheenaBDO, 2000000))
	sent := current(t, tr).Transfers[0]
	_, err = tr.MarkPaid(sheena, homeLoan.ID)
	require.NoError(t, err)

	require.NoError(t, tr.UndoTransfer(kevin, sent.ID))

	snap := current(t, tr)
	assert.Empty(t, snap.Transfers)
	got := statuses(snap)
	assert.Equal(t, domain.StatusPaid, got["BDO Home Loan"])
	assert.Equal(t, domain.StatusDue, got["BDO JCB CC"])
	assert.Equal(t, domain.StatusDue, got["BDO Unionpay CC"])

	assert.ErrorIs(t, tr.UndoTransfer(kevin, sent.ID), tracker.ErrTransferUnknown)

	var undos int64
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM events WHERE action = 'transfer.undo'").
		Scan(&undos).Error)
	assert.Equal(t, int64(1), undos)
}

func TestRecordTransferRefusals(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "Water")

	err := tr.RecordTransfer(kevin, p.CycleID, domain.KevinDirect, 100)
	assert.ErrorIs(t, err, tracker.ErrNotSheenaChannel)
	err = tr.RecordTransfer(kevin, p.CycleID, domain.SheenaBDO, 0)
	assert.ErrorIs(t, err, domain.ErrTransferEmpty)
	err = tr.RecordTransfer(kevin, 9999, domain.SheenaBDO, 100)
	assert.ErrorIs(t, err, tracker.ErrCycleUnknown)

	require.NoError(t, db.Exec("UPDATE cycles SET closed_at = CURRENT_TIMESTAMP WHERE id = ?",
		p.CycleID).Error)
	err = tr.RecordTransfer(kevin, p.CycleID, domain.SheenaBDO, 100)
	assert.ErrorIs(t, err, tracker.ErrCycleClosed)

	var transfers int64
	require.NoError(t, db.Raw("SELECT COUNT(*) FROM transfers").Scan(&transfers).Error)
	assert.Zero(t, transfers)
}

func TestRecordTransferRefusesAnAccountNothingIsPaidThrough(t *testing.T) {
	tr, db := newTracker(t)
	p := payableNamed(t, tr, "PSBank Car Loan")
	require.NoError(t, db.Exec("DELETE FROM payables WHERE id = ?", p.ID).Error)

	err := tr.RecordTransfer(kevin, p.CycleID, domain.SheenaPSBank, 100)

	assert.ErrorIs(t, err, tracker.ErrChannelUnused)
}

func TestSetAmountOnAFundedChannelAfterAnAutoPayGoesBackToFunded(t *testing.T) {
	tr, _ := newTracker(t)
	p := payableNamed(t, tr, "HSBC Mastercard CC")
	_, err := tr.SetAmount(kevin, p.ID, 0)
	require.NoError(t, err)
	require.NoError(t, tr.RecordTransfer(kevin, p.CycleID, domain.SheenaBPI, 100))

	change, err := tr.SetAmount(kevin, p.ID, 500000)

	require.NoError(t, err)
	assert.Equal(t, domain.StatusFunded, change.After.Status)
}
