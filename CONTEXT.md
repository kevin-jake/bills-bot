# Bills

The household's replacement for its monthly sticky note: the list of bills to pay, what each
one came to, who settles it, when it is due, and whether it is done. It reminds the household
before anything is late, and keeps the history the sticky note threw away. It tracks Bills
only, not day-to-day spending.

## Language

**Bill**:
A named thing the household pays every month, with the Section it is listed under and the
Payment Channel it is paid through. It is the standing list entry, not any particular month's
amount.
_Avoid_: Payee, expense, account, item

**Section**:
A free-form label on a Bill, such as "BDO" or "Utilities", used to subtotal the history. It
does not decide where a Bill sits on the Board; the Payment Channel does.
_Avoid_: Group, bank, category

**Payment Channel**:
Who pays a Bill and out of which account: Kevin directly, one of Sheena's accounts, or charged
to a named card. It determines whether a Bill can be Funded and which Transfer it counts toward.
For an Auto-debited Bill it names the account Sheena relays from. A Bill can be moved to another
Payment Channel at any time: its unpaid Payables move with it, and Paid ones keep the Payment
Channel they were paid through.
_Avoid_: Method, source, payer, account

**Auto-debited**:
Said of a Bill the bank collects by itself from one of Kevin's own accounts on its Due day. The
household never pays it; it only makes sure the Relay lands first.
_Avoid_: Autopay, automatic, ADA

**Due day**:
The day of the month a Bill usually falls due: exact for a card or loan, whose bank fixes it,
and approximate for a utility, whose date moves a little each month. It is the standing default
each month's Due date starts from. A day past the end of a short month means that month's last
day.
_Avoid_: Deadline, cut-off, statement date

**Due date**:
The actual date by which one Payable must be paid. It starts as the Bill's Due day and is
corrected when that month's statement says otherwise.
_Avoid_: Deadline, cut-off

**Pay day**:
The day of the month, the 15th, on which the household aims to pay everything still unpaid. It
is a target and not a deadline: nothing is late for missing Pay day, only for missing its Due
date.
_Avoid_: Due date, deadline, payment date

**Cycle**:
One calendar month's copy of the Bill list, created on the first of the month or on demand,
with every amount blank. Cycles overlap when an older one still has unpaid Payables.
_Avoid_: Period, billing period, batch, month on its own

**Payable**:
One Bill's obligation within one Cycle: its amount, and whether it is due, funded or paid.
_Avoid_: Due, line, item, entry, instance

**Transfer**:
The money Kevin sends into one of Sheena's accounts for a Cycle so she can pay the Bills on that
Payment Channel. It compares what was needed with what was actually sent.
_Avoid_: Deposit, remittance, top-up, settlement

**Relay**:
Sheena's same-bank transfer from her account into Kevin's, so that an Auto-debited Bill can be
collected. Kevin's source bank cannot reach those accounts directly, which is why the money
goes through hers. It is the household's last action on such a Bill.
_Avoid_: Forward, pass-through, second transfer

**Board**:
The app's main screen, showing one Cycle with its Payables grouped by Payment Channel, so that
each group is one person's work from one account and carries that account's Transfer. Within a
group the soonest Due date comes first.
_Avoid_: List, dashboard, home screen, sticky note

**Reminder**:
What the household is sent about Payables that are still unpaid. There are two kinds. On Pay
day, one Reminder lists everything unpaid across every open Cycle, soonest Due date first. And
each unpaid Payable causes its own, by default three days before its Due date, the day before,
and on the day. The same rule covers every Bill: one that must be paid before Pay day is simply
one whose Due date comes first. A Paid Payable never causes a Reminder, and none is sent when
nothing is outstanding.
_Avoid_: Alert, notification, nag, digest

## Payable states

**Unknown amount**:
A Payable whose amount has not been entered yet. Not the same as zero: an unknown amount keeps
its Transfer tentative, while a zero amount means nothing is due.
_Avoid_: Blank, empty, TBD, null

**Funded**:
A Payable on one of Sheena's channels whose Transfer has been sent, but which Sheena has not yet
paid.
_Avoid_: Pending, transferred, ready

**Paid**:
A Payable that has been settled with the payee, or whose charge has been confirmed on a card
statement. A Payable of an Auto-debited Bill is Paid once its Relay lands, not when the bank
collects. Paid is a single flip; there are no partial payments.
_Avoid_: Done, settled, cleared, completed

## Money

**To settle**:
What is left to pay in a Cycle. An operational figure for working through the list, not a
measure of spending: it excludes Bills charged to a card, whose amounts already sit inside that
card's balance.
_Avoid_: Total, grand total

**Cash out**:
The money that genuinely leaves the household in a Cycle, being the Bills Kevin pays directly.
Everything else is internal movement, because funding Sheena's accounts returns as a charge on
the card Kevin settles in cash.
_Avoid_: Spend, outflow, net total
