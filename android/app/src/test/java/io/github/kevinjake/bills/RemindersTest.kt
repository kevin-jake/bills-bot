package io.github.kevinjake.bills

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.Instant

class RemindersTest {
    private val now = Instant.parse("2027-01-10T00:00:00Z")
    private val tomorrow = now.plusSeconds(86_400)
    private val bahay = Reminder("due:77:3", tomorrow, "Bahay is due in 3 days", "amount not entered yet")
    private val payDay = Reminder("payday:2027-01-15", now.plusSeconds(5 * 86_400), "Pay day: 2 bills unpaid", "Bahay\nWater")
    private val delayed = Reminder("due:12:0", now.minusSeconds(30), "Water is due today", "due 10 Jan")

    private fun nothingToDo(held: List<Reminder>) = Plan(emptyList(), emptyList(), held)

    @Test fun `the first sync schedules everything`() =
        assertEquals(
            Plan(emptyList(), listOf(bahay, payDay), listOf(bahay, payDay)),
            plan(emptyList(), listOf(bahay, payDay), now),
        )

    @Test fun `an unchanged response does nothing`() =
        assertEquals(nothingToDo(listOf(bahay, payDay)), plan(listOf(bahay, payDay), listOf(bahay, payDay), now))

    @Test fun `a new Reminder is scheduled beside the ones held`() =
        assertEquals(
            Plan(emptyList(), listOf(payDay), listOf(bahay, payDay)),
            plan(listOf(bahay), listOf(bahay, payDay), now),
        )

    @Test fun `a Reminder missing from the response is cancelled`() =
        assertEquals(
            Plan(listOf(bahay), emptyList(), listOf(payDay)),
            plan(listOf(bahay, payDay), listOf(payDay), now),
        )

    @Test fun `a changed time replaces the one held`() {
        val later = bahay.copy(at = tomorrow.plusSeconds(86_400))
        assertEquals(Plan(emptyList(), listOf(later), listOf(later)), plan(listOf(bahay), listOf(later), now))
    }

    @Test fun `changed text replaces the one held`() {
        val worded = bahay.copy(body = "₱1.00 · due 15 Jan")
        assertEquals(Plan(emptyList(), listOf(worded), listOf(worded)), plan(listOf(bahay), listOf(worded), now))
    }

    @Test fun `an empty response cancels everything still ahead`() =
        assertEquals(
            Plan(listOf(bahay, payDay), emptyList(), emptyList()),
            plan(listOf(bahay, payDay), emptyList(), now),
        )

    @Test fun `a Reminder whose alarm Android delayed is not cancelled`() {
        assertEquals(nothingToDo(listOf(delayed)), plan(listOf(delayed), emptyList(), now))
        val atThisMoment = delayed.copy(at = now)
        assertEquals(nothingToDo(listOf(atThisMoment)), plan(listOf(atThisMoment), emptyList(), now))
    }

    @Test fun `a past Reminder that is no longer held was shown, and is not shown again`() =
        assertEquals(nothingToDo(emptyList()), plan(emptyList(), listOf(delayed), now))

    @Test fun `a shown Reminder comes again when its Due date moves later`() {
        val moved = delayed.copy(at = tomorrow)
        assertEquals(Plan(emptyList(), listOf(moved), listOf(moved)), plan(emptyList(), listOf(moved), now))
    }

    @Test fun `the server's answer is read`() =
        assertEquals(
            listOf(
                Reminder("due:77:3", Instant.parse("2027-01-12T00:00:00Z"), "Bahay is due in 3 days", "amount not entered yet · due 15 Jan"),
                Reminder("payday:2027-01-15", Instant.parse("2027-01-15T00:00:00Z"), "Pay day: 2 bills unpaid", "Bahay\nWater"),
            ),
            parseReminders(
                """{"reminders":[
                {"id":"due:77:3","at":"2027-01-12T08:00:00+08:00","title":"Bahay is due in 3 days","body":"amount not entered yet · due 15 Jan"},
                {"id":"payday:2027-01-15","at":"2027-01-15T08:00:00+08:00","title":"Pay day: 2 bills unpaid","body":"Bahay\nWater"}]}""",
            ),
        )

    @Test fun `nothing outstanding is an answer too`() = assertEquals(emptyList<Reminder>(), parseReminders("""{"reminders":[]}"""))

    @Test fun `anything else is no answer at all`() {
        for (json in listOf(
            "", "sign in first", "<!DOCTYPE html>", "[]", "{}", """{"reminders":null}""", """{"reminders":[{}]}""",
            """{"reminders":[{"id":"a","at":"2027-01-12T08:00:00+08:00","title":"no body"}]}""",
            """{"reminders":[{"id":"a","at":"2027-01-12T08:00:00","title":"no offset","body":""}]}""",
            """{"reminders":[{"id":"a","at":"12 Jan","title":"not a time","body":""}]}""",
            """{"reminders":[{"id":"a","at":"2027-01-12T08:00:00+08:00","title":"cut sh""",
        )) assertNull(json, parseReminders(json))
    }

    @Test fun `what is written is read back the same`() =
        assertEquals(listOf(bahay, payDay), parseReminders(writeReminders(listOf(bahay, payDay))))
}
