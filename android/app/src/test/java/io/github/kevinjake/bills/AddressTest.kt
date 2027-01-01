package io.github.kevinjake.bills

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class AddressTest {
    private fun refused(why: Int, typed: String, httpAllowed: Boolean = false) =
        assertEquals(typed, why, assertThrows(BadAddress::class.java) { normaliseAddress(typed, httpAllowed) }.why)

    @Test fun `an address is written one way however it was typed`() {
        for (typed in listOf(
            "bills.example.com", " bills.example.com/ ", "https://bills.example.com", "HTTPS://Bills.Example.com/",
            "https://bills.example.com:443", "https://bills.example.com/history?month=2027-01#sections",
        )) assertEquals("https://bills.example.com", normaliseAddress(typed, httpAllowed = false))
    }

    @Test fun `a port is kept`() {
        assertEquals("https://192.0.2.7:8080", normaliseAddress("192.0.2.7:8080", httpAllowed = true))
        assertEquals("http://192.0.2.7:8080", normaliseAddress("http://192.0.2.7:8080/", httpAllowed = true))
        assertEquals("http://192.0.2.7", normaliseAddress("http://192.0.2.7:80", httpAllowed = true))
    }

    @Test fun `plain http is refused unless allowed`() = refused(R.string.address_http, "http://bills.example.com")

    @Test fun `what is no address is refused`() {
        refused(R.string.address_empty, "  ")
        for (typed in listOf("my bills", "https://", "ftp://bills.example.com", "file:///sdcard", "https://kevin@bills.example.com")) {
            refused(R.string.address_invalid, typed, httpAllowed = true)
        }
    }
}
