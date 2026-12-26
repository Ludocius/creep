// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.InputStream;
import java.net.InetSocketAddress;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.ResultSet;
import java.sql.Statement;

public class NotesApp {
    static String param(HttpExchange ex, String name) {
        String query = ex.getRequestURI().getQuery();
        if (query == null) {
            return "";
        }
        for (String pair : query.split("&")) {
            String[] kv = pair.split("=", 2);
            if (kv.length == 2 && kv[0].equals(name)) {
                return java.net.URLDecoder.decode(kv[1], StandardCharsets.UTF_8);
            }
        }
        return "";
    }

    static void reply(HttpExchange ex, int status, String body) throws java.io.IOException {
        byte[] bytes = body.getBytes(StandardCharsets.UTF_8);
        ex.sendResponseHeaders(status, bytes.length);
        ex.getResponseBody().write(bytes);
        ex.close();
    }

    static void search(HttpExchange ex) throws Exception {
        String q = param(ex, "q");
        try (Connection db = DriverManager.getConnection(System.getenv("DATABASE_URL"));
             Statement stmt = db.createStatement()) {
            ResultSet rs = stmt.executeQuery("SELECT title FROM notes WHERE title LIKE '%" + q + "%'");
            StringBuilder out = new StringBuilder();
            while (rs.next()) {
                out.append(rs.getString("title")).append('\n');
            }
            reply(ex, 200, out.toString());
        }
    }

    static void preview(HttpExchange ex) throws Exception {
        String url = param(ex, "url");
        try (InputStream in = new URL(url).openStream()) {
            reply(ex, 200, Integer.toString(in.readAllBytes().length));
        }
    }

    public static void main(String[] args) throws Exception {
        HttpServer server = HttpServer.create(new InetSocketAddress(8000), 0);
        server.createContext("/notes/search", ex -> { try { search(ex); } catch (Exception e) { reply(ex, 500, ""); } });
        server.createContext("/notes/preview", ex -> { try { preview(ex); } catch (Exception e) { reply(ex, 500, ""); } });
        server.start();
    }
}
