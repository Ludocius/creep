// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

import com.sun.net.httpserver.{HttpExchange, HttpServer}
import java.net.{InetSocketAddress, URLDecoder}
import java.nio.charset.StandardCharsets
import java.nio.file.{Files, Paths}
import java.sql.DriverManager

object Notes {
  val UploadDir = "/srv/uploads"
  val NameShape = "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$".r

  def param(ex: HttpExchange, name: String): String =
    Option(ex.getRequestURI.getQuery).getOrElse("").split("&").toSeq
      .map(_.split("=", 2))
      .collectFirst { case Array(k, v) if k == name => URLDecoder.decode(v, StandardCharsets.UTF_8) }
      .getOrElse("")

  def reply(ex: HttpExchange, body: Array[Byte]): Unit = {
    ex.sendResponseHeaders(200, body.length.toLong)
    ex.getResponseBody.write(body)
    ex.close()
  }

  def search(ex: HttpExchange): Unit = {
    val q = param(ex, "q")
    val db = DriverManager.getConnection(sys.env("DATABASE_URL"))
    try {
      val stmt = db.prepareStatement("SELECT title FROM notes WHERE title LIKE ?")
      stmt.setString(1, s"%$q%")
      val rs = stmt.executeQuery()
      val titles = Iterator.continually(rs).takeWhile(_.next()).map(_.getString("title")).toList
      reply(ex, titles.mkString("\n").getBytes(StandardCharsets.UTF_8))
    } finally db.close()
  }

  def attachment(ex: HttpExchange): Unit = {
    val name = param(ex, "name")
    if (NameShape.matches(name)) reply(ex, Files.readAllBytes(Paths.get(UploadDir, name)))
    else reply(ex, Array.emptyByteArray)
  }

  def main(args: Array[String]): Unit = {
    val server = HttpServer.create(new InetSocketAddress(8000), 0)
    server.createContext("/notes/search", ex => search(ex))
    server.createContext("/attachments", ex => attachment(ex))
    server.start()
  }
}
