package io.github.kevinjake.bills

import java.net.URI
import java.net.URISyntaxException

/** Says why an address cannot be used. [why] is the string resource that explains it. */
class BadAddress(val why: Int) : Exception()

/**
 * Turns what someone typed into `scheme://host[:port]`, which is also how the origin of a page is
 * written. Anything after the host is dropped, since the app always starts at the Board.
 */
fun normaliseAddress(typed: String, httpAllowed: Boolean): String {
    val address = typed.trim()
    if (address.isEmpty()) throw BadAddress(R.string.address_empty)

    val uri = try {
        URI(if ("://" in address) address else "https://$address")
    } catch (_: URISyntaxException) {
        throw BadAddress(R.string.address_invalid)
    }
    val scheme = uri.scheme.lowercase()
    val host = uri.host?.lowercase()
    if (host == null || uri.userInfo != null || scheme !in setOf("http", "https")) {
        throw BadAddress(R.string.address_invalid)
    }
    if (scheme == "http" && !httpAllowed) throw BadAddress(R.string.address_http)

    val usual = if (scheme == "https") 443 else 80
    return "$scheme://$host" + if (uri.port == -1 || uri.port == usual) "" else ":${uri.port}"
}
