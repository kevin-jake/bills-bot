package io.github.kevinjake.bills

import org.json.JSONArray
import org.json.JSONException
import org.json.JSONObject
import java.time.DateTimeException
import java.time.Instant
import java.time.OffsetDateTime

/** One thing the household is told about Payables that are still unpaid, and when. */
data class Reminder(val id: String, val at: Instant, val title: String, val body: String)

/** Reads what `GET /api/reminders` answers, or returns null when any of it is not as agreed. */
fun parseReminders(json: String): List<Reminder>? =
    try {
        val list = JSONObject(json).getJSONArray("reminders")
        List(list.length()) { i ->
            val reminder = list.getJSONObject(i)
            Reminder(
                id = reminder.getString("id"),
                at = OffsetDateTime.parse(reminder.getString("at")).toInstant(),
                title = reminder.getString("title"),
                body = reminder.getString("body"),
            )
        }
    } catch (_: JSONException) {
        null
    } catch (_: DateTimeException) {
        null
    }

/** Writes Reminders the way the server does, so that [parseReminders] reads both. */
fun writeReminders(reminders: List<Reminder>): String =
    JSONObject().put("reminders", JSONArray(reminders.map {
        JSONObject().put("id", it.id).put("at", it.at.toString()).put("title", it.title).put("body", it.body)
    })).toString()

/** What a phone does about a response: alarms to cancel, alarms to set, and what it then holds. */
data class Plan(val cancel: List<Reminder>, val schedule: List<Reminder>, val held: List<Reminder>)

/**
 * Compares the Reminders a phone holds, which are those it has not shown yet, with the ones the
 * server says are still to come.
 */
fun plan(held: List<Reminder>, response: List<Reminder>, now: Instant): Plan {
    val wanted = response.associateBy { it.id }
    val known = held.associateBy { it.id }

    // One whose time has passed is missing because the server only names later ones. Android may
    // have delayed its alarm, so it must still come.
    val cancel = held.filter { it.id !in wanted && it.at > now }
    // One whose time has passed and that is not held was already shown.
    val schedule = response.filter { if (it.id in known) it != known[it.id] else it.at > now }

    val replaced = (cancel + schedule).map { it.id }.toSet()
    return Plan(cancel, schedule, held.filter { it.id !in replaced } + schedule)
}
