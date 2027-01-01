package tracker_test

import (
	"testing"

	"github.com/kevin-jake/bills-bot/internal/domain"
	"github.com/kevin-jake/bills-bot/internal/storage"
	"github.com/kevin-jake/bills-bot/internal/storage/storagetest"
	"github.com/kevin-jake/bills-bot/internal/tracker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// billNamed finds a seeded Bill by the name the sticky note gives it.
func billNamed(t *testing.T, tr *tracker.Tracker, name string) domain.Bill {
	t.Helper()

	bills, err := tr.AllBills()
	require.NoError(t, err)
	for _, bill := range bills {
		if bill.Name == name {
			return bill
		}
	}
	t.Fatalf("no bill called %q", name)
	return domain.Bill{}
}

// lineOf finds a Bill's line in a Snapshot.
func lineOf(t *testing.T, snap domain.Snapshot, billID int64) domain.Payable {
	t.Helper()

	for _, p := range snap.Payables {
		if p.BillID == billID {
			return p
		}
	}
	t.Fatalf("bill %d has no line in %s", billID, snap.Cycle.Month)
	return domain.Payable{}
}

// openSeptember opens the seeded month, which is what every propagation test changes.
func openSeptember(t *testing.T, tr *tracker.Tracker) domain.Snapshot {
	t.Helper()

	snap, opened, err := tr.OpenCycle(kevin, domain.Month{Year: 2026, Month: 9})
	require.NoError(t, err)
	require.True(t, opened)
	return snap
}

// current reads the Cycle as it stands now.
func current(t *testing.T, tr *tracker.Tracker) domain.Snapshot {
	t.Helper()

	snap, err := tr.CurrentSnapshot()
	require.NoError(t, err)
	return snap
}

// edit saves a Bill with change made to it and the rest as it stands.
func edit(t *testing.T, tr *tracker.Tracker, billID int64, change func(*tracker.BillSpec)) error {
	t.Helper()

	bills, err := tr.AllBills()
	require.NoError(t, err)
	sections, err := tr.Sections()
	require.NoError(t, err)
	var spec tracker.BillSpec
	for _, bill := range bills {
		for _, section := range sections {
			if bill.ID == billID && bill.SectionID == section.ID {
				spec = specOf(bill, section.Name)
			}
		}
	}
	change(&spec)
	return tr.EditBill(kevin, billID, spec)
}

func renamed(name string) func(*tracker.BillSpec) {
	return func(s *tracker.BillSpec) { s.Name = name }
}

func movedTo(section string) func(*tracker.BillSpec) {
	return func(s *tracker.BillSpec) { s.Section = section }
}

func paidThrough(channel domain.Channel, cardName string) func(*tracker.BillSpec) {
	return func(s *tracker.BillSpec) { s.Channel, s.CardName = channel, cardName }
}

func TestRenameBillRenamesItInEveryMonth(t *testing.T) {
	tr, _ := newTracker(t)
	openSeptember(t, tr)
	pldt := billNamed(t, tr, "Internet PLDT")

	require.NoError(t, edit(t, tr, pldt.ID, renamed("  PLDT Fibre  ")))
	assert.Equal(t, pldt.ID, billNamed(t, tr, "PLDT Fibre").ID, "the name is trimmed")
	assert.Equal(t, "PLDT Fibre", lineOf(t, current(t, tr), pldt.ID).BillName,
		"the name is read live, so the open month renames with it")
}

func TestRenameACardRepointsEverythingChargedToIt(t *testing.T) {
	tr, db := newTracker(t)
	openSeptember(t, tr)
	airmiles := billNamed(t, tr, "RCBC Visa Airmiles")

	require.NoError(t, edit(t, tr, airmiles.ID, renamed("RCBC Airmiles Visa")))
	pldt := billNamed(t, tr, "Internet PLDT")
	assert.Equal(t, "RCBC Airmiles Visa", pldt.CardName, "the standing list follows the rename")
	assert.Equal(t, "RCBC Airmiles Visa", lineOf(t, current(t, tr), pldt.ID).CardName,
		"so does the snapshot on the open month's payable")

	var stale int64
	require.NoError(t, db.Model(&storage.Payable{}).
		Where("card_name = ?", "RCBC Visa Airmiles").Count(&stale).Error)
	assert.Zero(t, stale, "no charge is left pointing at a card that is gone")
}

func TestRenameRefusesANameAlreadyOnTheList(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")

	assert.ErrorIs(t, edit(t, tr, water.ID, renamed("batelec")), tracker.ErrBillExists,
		"the match is case-insensitive, as the index is")
	assert.Equal(t, "Water", billNamed(t, tr, "Water").Name, "nothing was changed")
}

func TestRenameToItsOwnNameIsAllowed(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")

	require.NoError(t, edit(t, tr, water.ID, renamed("WATER")))
	assert.Equal(t, water.ID, billNamed(t, tr, "WATER").ID, "a bill may be recapitalised")
}

func TestMoveBillListsItUnderAnotherSectionLast(t *testing.T) {
	tr, _ := newTracker(t)
	openSeptember(t, tr)
	water := billNamed(t, tr, "Water")

	require.NoError(t, edit(t, tr, water.ID, movedTo("bahay")))
	assert.Equal(t, []string{"Bahay", "Water"}, sectionNames(t, tr, "Bahay"),
		"it joins the end of its new section, which is matched case-insensitively")
	assert.Equal(t, billNamed(t, tr, "Bahay").SectionID, lineOf(t, current(t, tr), water.ID).SectionID,
		"the open month regroups it too")
}

func TestMoveBillRefusesASectionThatIsNotThere(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")

	assert.ErrorIs(t, edit(t, tr, water.ID, movedTo("Sundries")), tracker.ErrSectionUnknown)
}

func TestChangingAChannelRefitsTheOpenMonthToItsTransfers(t *testing.T) {
	tr, _ := newTracker(t)
	snap := openSeptember(t, tr)
	bpiCC := billNamed(t, tr, "BPI Visa CC")
	water := billNamed(t, tr, "Water")

	// Money into BPI funds everything on that channel; Kevin's own bills are untouched.
	require.NoError(t, tr.RecordTransfer(kevin, snap.Cycle.ID, domain.SheenaBPI, 500_00))

	require.NoError(t, edit(t, tr, bpiCC.ID, paidThrough(domain.SheenaPSBank, "")))
	assert.Equal(t, domain.StatusDue, lineOf(t, current(t, tr), bpiCC.ID).Status,
		"moved to an account with no transfer, it goes back to due")
	assert.Equal(t, domain.SheenaPSBank, lineOf(t, current(t, tr), bpiCC.ID).Channel)

	require.NoError(t, edit(t, tr, water.ID, paidThrough(domain.SheenaBPI, "")))
	assert.Equal(t, domain.StatusFunded, lineOf(t, current(t, tr), water.ID).Status,
		"moved onto an account already funded, it is funded")
}

func TestChangingAChannelLeavesWhatIsPaidAloneAndClosedMonthsUntouched(t *testing.T) {
	tr, db := newTracker(t)
	snap := openSeptember(t, tr)
	water := billNamed(t, tr, "Water")

	_, err := tr.SetAmount(kevin, lineOf(t, snap, water.ID).ID, 1_234_00)
	require.NoError(t, err)
	_, err = tr.MarkPaid(kevin, lineOf(t, snap, water.ID).ID)
	require.NoError(t, err)

	require.NoError(t, edit(t, tr, water.ID, paidThrough(domain.SheenaBDO, "")))

	after := lineOf(t, current(t, tr), water.ID)
	assert.Equal(t, domain.StatusPaid, after.Status, "a paid line stays paid")
	assert.Equal(t, domain.KevinDirect, after.Channel, "and keeps the channel it was paid through")

	// Unpaid again, it is owed through wherever the bill is paid now.
	undone, err := undo(t, tr, kevin, after.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.SheenaBDO, undone.After.Channel)
	assert.Equal(t, domain.SheenaBDO, lineOf(t, undone.Snap, water.ID).Channel)

	// A closed month records what actually paid it, so it keeps the old channel.
	require.NoError(t, db.Exec(`UPDATE cycles SET closed_at = opened_at WHERE id = ?`, snap.Cycle.ID).Error)
	require.NoError(t, edit(t, tr, water.ID, paidThrough(domain.KevinDirect, "")))

	assert.Equal(t, domain.SheenaBDO, lineOf(t, current(t, tr), water.ID).Channel,
		"a settled month is left exactly as it was")
}

// specOf is a Bill as the spec that changes nothing about it.
func specOf(bill domain.Bill, section string) tracker.BillSpec {
	return tracker.BillSpec{Name: bill.Name, Section: section, Channel: bill.Channel, CardName: bill.CardName,
		CardLast4: bill.CardLast4, DueDay: bill.DueDay, DueNextMonth: bill.DueNextMonth, AutoDebited: bill.AutoDebited}
}

func TestEditBillLeavesAnEventOnlyForWhatChanged(t *testing.T) {
	tr, db := newTracker(t)
	openSeptember(t, tr)
	water := billNamed(t, tr, "Water")
	spec := specOf(water, "Utilities")

	require.NoError(t, tr.EditBill(kevin, water.ID, spec))
	assert.Equal(t, water, billNamed(t, tr, "Water"))
	assert.Empty(t, actionsFor(t, db, water.ID), "saving it as it stands is no change")

	spec.DueDay = 27
	require.NoError(t, tr.EditBill(kevin, water.ID, spec))
	assert.Equal(t, []string{"bill.due_day"}, actionsFor(t, db, water.ID))

	require.NoError(t, tr.EditBill(kevin, water.ID, tracker.BillSpec{Name: " Maynilad ", Section: "BDO",
		Channel: domain.SheenaBDO, CardLast4: "1234", DueDay: 3, DueNextMonth: true, AutoDebited: true}))
	assert.Equal(t, []string{"bill.rename", "bill.move_section", "bill.repoint", "bill.change_channel",
		"bill.card_last4", "bill.due_day", "bill.auto_debited"}, actionsFor(t, db, water.ID)[1:])
	after := billNamed(t, tr, "Maynilad")
	assert.Equal(t, "due 3 next month", after.DueLabel())
	assert.Equal(t, "1234", after.CardLast4)
	assert.True(t, after.AutoDebited)
	assert.Equal(t, []string{"BDO JCB CC", "BDO Unionpay CC", "BDO Home Loan", "Maynilad"}, sectionNames(t, tr, "BDO"))
	assert.Equal(t, domain.SheenaBDO, lineOf(t, current(t, tr), water.ID).Channel)
}

func TestEditBillIsAllOrNothing(t *testing.T) {
	tr, db := newTracker(t)
	openSeptember(t, tr)
	card := billNamed(t, tr, "RCBC Visa Airmiles")
	good := tracker.BillSpec{Name: "Airmiles", Section: "Utilities", Channel: domain.KevinDirect}

	for name, tt := range map[string]struct {
		spoil func(*tracker.BillSpec)
		want  error
	}{
		"blank name":    {func(s *tracker.BillSpec) { s.Name = " " }, domain.ErrNameRequired},
		"taken name":    {func(s *tracker.BillSpec) { s.Name = "water" }, tracker.ErrBillExists},
		"section":       {func(s *tracker.BillSpec) { s.Section = "Sundries" }, tracker.ErrSectionUnknown},
		"channel":       {func(s *tracker.BillSpec) { s.Channel = "venmo" }, domain.ErrChannelInvalid},
		"no card name":  {func(s *tracker.BillSpec) { s.Channel = domain.ChargedToCard }, domain.ErrCardNameRequired},
		"digits":        {func(s *tracker.BillSpec) { s.CardLast4 = "12" }, domain.ErrLast4Invalid},
		"due day, last": {func(s *tracker.BillSpec) { s.DueDay = 32 }, domain.ErrDueDayInvalid},
	} {
		spec := good
		tt.spoil(&spec)
		assert.ErrorIs(t, tr.EditBill(kevin, card.ID, spec), tt.want, name)
	}

	assert.Equal(t, card, billNamed(t, tr, "RCBC Visa Airmiles"))
	assert.Equal(t, "RCBC Visa Airmiles", billNamed(t, tr, "Internet PLDT").CardName, "nor were its charges repointed")
	assert.Equal(t, domain.SheenaBPI, lineOf(t, current(t, tr), card.ID).Channel)
	assert.Empty(t, actionsFor(t, db, card.ID))

	require.NoError(t, tr.EditBill(kevin, card.ID, good))
	pldt := billNamed(t, tr, "Internet PLDT")
	assert.Equal(t, "Airmiles", pldt.CardName)
	assert.Equal(t, "Airmiles", lineOf(t, current(t, tr), pldt.ID).CardName)
}

func TestChangingAChannelToACardNeedsTheCardsName(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")

	assert.ErrorIs(t, edit(t, tr, water.ID, paidThrough(domain.ChargedToCard, "")), domain.ErrCardNameRequired)

	assert.ErrorIs(t, edit(t, tr, water.ID, paidThrough(domain.KevinDirect, "BPI Visa CC")), domain.ErrCardNameUnwanted)

	require.NoError(t, edit(t, tr, water.ID, paidThrough(domain.ChargedToCard, "BPI Visa CC")))
	assert.Equal(t, "BPI Visa CC", billNamed(t, tr, "Water").CardName)
}

func TestCardDigitsAndDueDaysAreWrittenAndCleared(t *testing.T) {
	tr, _ := newTracker(t)
	bpiCC := billNamed(t, tr, "BPI Visa CC")

	require.NoError(t, edit(t, tr, bpiCC.ID, func(s *tracker.BillSpec) { s.CardLast4, s.DueDay = "4321", 14 }))
	changed := billNamed(t, tr, "BPI Visa CC")
	assert.Equal(t, "BPI Visa CC ••4321", changed.DisplayName())
	assert.Equal(t, "due 14", changed.DueLabel())

	require.NoError(t, edit(t, tr, bpiCC.ID, func(s *tracker.BillSpec) { s.CardLast4, s.DueDay = "", 0 }))
	changed = billNamed(t, tr, "BPI Visa CC")
	assert.Equal(t, "BPI Visa CC", changed.DisplayName())
	assert.Empty(t, changed.DueLabel(), "0 means no fixed day")
}

func TestReorderMovesABillWithinItsSectionAndRenumbersIt(t *testing.T) {
	tr, _ := newTracker(t)
	openSeptember(t, tr)
	homeLoan := billNamed(t, tr, "BDO Home Loan")

	require.NoError(t, tr.ReorderBill(kevin, homeLoan.ID, domain.Placement{Position: 1}))
	assert.Equal(t, []string{"BDO Home Loan", "BDO JCB CC", "BDO Unionpay CC"},
		sectionNames(t, tr, "BDO"), "the rest slide down")

	require.NoError(t, tr.ReorderBill(kevin, homeLoan.ID, domain.Placement{Step: 1}))
	assert.Equal(t, []string{"BDO JCB CC", "BDO Home Loan", "BDO Unionpay CC"},
		sectionNames(t, tr, "BDO"), "one step down swaps it with the next")

	require.NoError(t, tr.ReorderBill(kevin, homeLoan.ID, domain.Placement{Position: 99}))
	assert.Equal(t, []string{"BDO JCB CC", "BDO Unionpay CC", "BDO Home Loan"},
		sectionNames(t, tr, "BDO"), "a position past the end is the end")
}

func TestReorderShowsInEveryOpenMonth(t *testing.T) {
	tr, _ := newTracker(t)
	openSeptember(t, tr)
	homeLoan := billNamed(t, tr, "BDO Home Loan")

	require.NoError(t, tr.ReorderBill(kevin, homeLoan.ID, domain.Placement{Position: 1}))
	var bdo []string
	for _, group := range current(t, tr).SectionGroups() {
		if group.Section.Name != "BDO" {
			continue
		}
		for _, p := range group.Payables {
			bdo = append(bdo, p.BillName)
		}
	}
	assert.Equal(t, []string{"BDO Home Loan", "BDO JCB CC", "BDO Unionpay CC"}, bdo)
}

func TestReorderSectionMovesAHeadingForEveryMonth(t *testing.T) {
	tr, _ := newTracker(t)
	openSeptember(t, tr)

	moved, err := tr.ReorderSection(kevin, "utilities", domain.Placement{Position: 1})

	require.NoError(t, err)
	assert.Equal(t, "Utilities", moved.Name)
	assert.Equal(t, 1, moved.DisplayOrder)
	sections, err := tr.Sections()
	require.NoError(t, err)
	require.Len(t, sections, 9)
	assert.Equal(t, moved, sections[0])
	assert.Equal(t, "UnionBank", sections[1].Name, "the rest slide down")
	assert.Equal(t, 2, sections[1].DisplayOrder)

	assert.Equal(t, "Utilities", current(t, tr).SectionGroups()[0].Section.Name, "the open month regroups at once")
}

func TestReorderSectionRefusesAHeadingThatIsNotThere(t *testing.T) {
	tr, _ := newTracker(t)

	_, err := tr.ReorderSection(kevin, "Sundries", domain.Placement{Step: -1})

	assert.ErrorIs(t, err, tracker.ErrSectionUnknown)
}

func TestArchiveTakesTheUnpaidLinesOffTheOpenBoardAndKeepsThePaidOnes(t *testing.T) {
	tr, _ := newTracker(t)
	snap := openSeptember(t, tr)
	water := billNamed(t, tr, "Water")
	batelec := billNamed(t, tr, "Batelec")

	_, err := tr.SetAmount(kevin, lineOf(t, snap, water.ID).ID, 1_234_00)
	require.NoError(t, err)
	_, err = tr.MarkPaid(kevin, lineOf(t, snap, water.ID).ID)
	require.NoError(t, err)

	require.NoError(t, tr.ArchiveBill(kevin, water.ID))
	assert.Equal(t, domain.StatusPaid, lineOf(t, current(t, tr), water.ID).Status,
		"a paid line is a record of the month and stays")

	require.NoError(t, tr.ArchiveBill(kevin, batelec.ID))
	assert.Len(t, current(t, tr).Payables, 12, "an unpaid line leaves the board")
	for _, p := range current(t, tr).Payables {
		assert.NotEqual(t, batelec.ID, p.BillID, "Batelec is off the september board")
	}
	assert.True(t, billNamed(t, tr, "Batelec").Archived)

	list, err := tr.BillList()
	require.NoError(t, err)
	for _, section := range list {
		for _, bill := range section.Bills {
			assert.NotEqual(t, "Batelec", bill.Name, "an archived bill is off the standing list")
		}
	}
}

func TestArchiveKeepsTheHistoryOfTheMonthsItWasPaidIn(t *testing.T) {
	tr, _ := newTracker(t)
	snap := openSeptember(t, tr)
	water := billNamed(t, tr, "Water")

	_, err := tr.SetAmount(kevin, lineOf(t, snap, water.ID).ID, 1_234_00)
	require.NoError(t, err)
	_, err = tr.MarkPaid(kevin, lineOf(t, snap, water.ID).ID)
	require.NoError(t, err)
	require.NoError(t, tr.ArchiveBill(kevin, water.ID))

	history, err := tr.History(water.ID)

	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	assert.Equal(t, domain.Month{Year: 2026, Month: 9}, history.Entries[0].Month)
	assert.Equal(t, "Kevin", history.Entries[0].PaidBy)
}

func TestArchivingTheLastUnpaidBillClosesTheMonth(t *testing.T) {
	tr := tracker.New(storagetest.OpenEmpty(t))
	_, err := tr.AddSection(kevin, "Utilities")
	require.NoError(t, err)
	settled, err := tr.AddBill(kevin, tracker.BillSpec{
		Name: "Water", Section: "Utilities", Channel: domain.KevinDirect})
	require.NoError(t, err)
	going, err := tr.AddBill(kevin, tracker.BillSpec{
		Name: "Batelec", Section: "Utilities", Channel: domain.KevinDirect})
	require.NoError(t, err)

	snap := openSeptember(t, tr)
	_, err = tr.SetAmount(kevin, lineOf(t, snap, settled.ID).ID, 0)
	require.NoError(t, err)

	require.NoError(t, tr.ArchiveBill(kevin, going.ID))
	assert.True(t, current(t, tr).Cycle.Closed(), "nothing is left owing, so the month is settled")
}

func TestAnArchivedBillIsKeptRatherThanEdited(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")
	require.NoError(t, tr.ArchiveBill(kevin, water.ID))

	assert.ErrorIs(t, edit(t, tr, water.ID, renamed("Maynilad")), tracker.ErrBillArchived)

	assert.ErrorIs(t, edit(t, tr, water.ID, paidThrough(domain.SheenaBDO, "")), tracker.ErrBillArchived)

	assert.ErrorIs(t, tr.ArchiveBill(kevin, water.ID), tracker.ErrBillArchived, "archiving twice is not a change")
}

func TestRestorePutsABillBackWithABlankLineInEveryOpenMonth(t *testing.T) {
	tr, _ := newTracker(t)
	snap := openSeptember(t, tr)
	batelec := billNamed(t, tr, "Batelec")

	_, err := tr.SetAmount(kevin, lineOf(t, snap, batelec.ID).ID, 999_00)
	require.NoError(t, err)
	require.NoError(t, tr.ArchiveBill(kevin, batelec.ID))

	require.NoError(t, tr.RestoreBill(kevin, batelec.ID))
	assert.Equal(t, batelec, billNamed(t, tr, "Batelec"))

	back := lineOf(t, current(t, tr), batelec.ID)
	assert.Equal(t, domain.StatusDue, back.Status)
	require.True(t, back.AmountKnown(), "the line was withdrawn, not deleted")
	assert.EqualValues(t, 999_00, *back.AmountCents, "so its figure comes back with it")
}

func TestArchivingHidesTheLineFromTheHistoryUntilItIsRestored(t *testing.T) {
	tr, _ := newTracker(t)
	snap := openSeptember(t, tr)
	batelec := billNamed(t, tr, "Batelec")

	_, err := tr.SetAmount(kevin, lineOf(t, snap, batelec.ID).ID, 999_00)
	require.NoError(t, err)
	require.NoError(t, tr.ArchiveBill(kevin, batelec.ID))

	history, err := tr.History(batelec.ID)
	require.NoError(t, err)
	assert.Empty(t, history.Entries, "a month it was withdrawn from owes nothing to show")

	require.NoError(t, tr.RestoreBill(kevin, batelec.ID))

	history, err = tr.History(batelec.ID)
	require.NoError(t, err)
	assert.Len(t, history.Entries, 1, "and has it again once the bill is back")
}

func TestRestoringWhatClosedAMonthOpensItAgain(t *testing.T) {
	tr := tracker.New(storagetest.OpenEmpty(t))
	_, err := tr.AddSection(kevin, "Utilities")
	require.NoError(t, err)
	settled, err := tr.AddBill(kevin, tracker.BillSpec{
		Name: "Water", Section: "Utilities", Channel: domain.KevinDirect})
	require.NoError(t, err)
	going, err := tr.AddBill(kevin, tracker.BillSpec{
		Name: "Batelec", Section: "Utilities", Channel: domain.KevinDirect})
	require.NoError(t, err)

	snap := openSeptember(t, tr)
	_, err = tr.SetAmount(kevin, lineOf(t, snap, settled.ID).ID, 0)
	require.NoError(t, err)
	require.NoError(t, tr.ArchiveBill(kevin, going.ID))
	require.True(t, current(t, tr).Cycle.Closed())

	require.NoError(t, tr.RestoreBill(kevin, going.ID))
	assert.False(t, current(t, tr).Cycle.Closed(), "September owes something again")
}

func TestRestoreRefusesWhenTheNameHasBeenTakenBack(t *testing.T) {
	tr, _ := newTracker(t)
	water := billNamed(t, tr, "Water")
	require.NoError(t, tr.ArchiveBill(kevin, water.ID))
	_, err := tr.AddBill(kevin, tracker.BillSpec{
		Name: "water", Section: "Utilities", Channel: domain.KevinDirect})
	require.NoError(t, err)

	assert.ErrorIs(t, tr.RestoreBill(kevin, water.ID), tracker.ErrBillExists)
}

func TestRestoreRefusesABillThatNeverLeft(t *testing.T) {
	tr, _ := newTracker(t)

	assert.ErrorIs(t, tr.RestoreBill(kevin, billNamed(t, tr, "Water").ID), tracker.ErrBillActive)
}

func TestAChangeLeavesASettledMonthClosed(t *testing.T) {
	tr, db := newTracker(t)
	snap := openSeptember(t, tr)
	require.NoError(t, db.Exec(`UPDATE cycles SET closed_at = opened_at WHERE id = ?`, snap.Cycle.ID).Error)

	require.NoError(t, edit(t, tr, billNamed(t, tr, "Water").ID, renamed("Maynilad")))
	assert.True(t, current(t, tr).Cycle.Closed(), "a settled month is a record")
}

func TestAChangeToTheListIsRefusedForABillThatIsNotThere(t *testing.T) {
	tr, _ := newTracker(t)

	assert.ErrorIs(t, edit(t, tr, 9999, renamed("Anything")), tracker.ErrBillUnknown)
}

func TestEveryChangeToTheListLeavesItsOwnEvent(t *testing.T) {
	tr, db := newTracker(t)
	openSeptember(t, tr)
	water := billNamed(t, tr, "Water")

	require.NoError(t, edit(t, tr, water.ID, renamed("Maynilad")))
	require.NoError(t, edit(t, tr, water.ID, movedTo("Bahay")))
	require.NoError(t, edit(t, tr, water.ID, paidThrough(domain.SheenaBDO, "")))
	require.NoError(t, tr.ArchiveBill(kevin, water.ID))

	assert.Equal(t, []string{
		"bill.rename", "bill.move_section", "bill.repoint", "bill.change_channel",
		"bill.unlist", "bill.archive",
	}, actionsFor(t, db, water.ID))

	require.NoError(t, tr.RestoreBill(kevin, water.ID))
	assert.Equal(t, []string{"bill.relist", "bill.restore"},
		actionsFor(t, db, water.ID)[6:], "and putting it back leaves its own")
}

// actionsFor lists the audit trail left about one Bill, oldest first.
func actionsFor(t *testing.T, db *gorm.DB, billID int64) []string {
	t.Helper()

	var events []storage.Event
	require.NoError(t, db.Where("bill_id = ? AND action != 'cycle.open'", billID).
		Order("id").Find(&events).Error)

	actions := make([]string, 0, len(events))
	for _, e := range events {
		actions = append(actions, e.Action)
	}
	return actions
}

// sectionNames lists the active Bills under one heading, in display order.
func sectionNames(t *testing.T, tr *tracker.Tracker, section string) []string {
	t.Helper()

	list, err := tr.BillList()
	require.NoError(t, err)
	for _, group := range list {
		if group.Section.Name != section {
			continue
		}
		names := make([]string, 0, len(group.Bills))
		for _, bill := range group.Bills {
			names = append(names, bill.Name)
		}
		return names
	}
	t.Fatalf("no section called %q", section)
	return nil
}
