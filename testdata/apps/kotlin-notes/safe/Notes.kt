// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

import com.sun.net.httpserver.HttpExchange
import com.sun.net.httpserver.HttpServer
import java.net.InetSocketAddress
import java.net.URLDecoder
import java.sql.DriverManager

val hostShape = Regex("^[A-Za-z0-9][A-Za-z0-9.-]{0,252}$")

fun param(ex: HttpExchange, name: String): String =
    (ex.requestURI.query ?: "").split("&")
        .map { it.split("=", limit = 2) }
        .firstOrNull { it.size == 2 && it[0] == name }
        ?.let { URLDecoder.decode(it[1], Charsets.UTF_8) } ?: ""

fun reply(ex: HttpExchange, body: String) {
    val bytes = body.toByteArray()
    ex.sendResponseHeaders(200, bytes.size.toLong())
    ex.responseBody.use { it.write(bytes) }
}

fun search(ex: HttpExchange) {
    val q = param(ex, "q")
    DriverManager.getConnection(System.getenv("DATABASE_URL")).use { db ->
        val stmt = db.prepareStatement("SELECT title FROM notes WHERE title LIKE ?")
        stmt.setString(1, "%$q%")
        val rs = stmt.executeQuery()
        val titles = buildList { while (rs.next()) add(rs.getString("title")) }
        reply(ex, titles.joinToString("\n"))
    }
}

fun ping(ex: HttpExchange) {
    val host = param(ex, "host")
    if (!hostShape.matches(host)) {
        reply(ex, "bad host")
        return
    }
    val proc = ProcessBuilder("ping", "-c", "1", "--", host).start()
    reply(ex, proc.inputStream.bufferedReader().readText())
}

fun main() {
    val server = HttpServer.create(InetSocketAddress(8000), 0)
    server.createContext("/notes/search") { search(it) }
    server.createContext("/diagnostics/ping") { ping(it) }
    server.start()
}
