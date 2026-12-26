# Notes service.
#
# Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

defmodule Notes.Router do
  use Plug.Router

  @host_shape ~r/\A[A-Za-z0-9][A-Za-z0-9.-]{0,252}\z/
  @preview_hosts ["docs.example.com", "wiki.example.com"]

  plug :match
  plug Plug.Parsers, parsers: [:urlencoded]
  plug :dispatch

  defp allowed_preview?(url) do
    uri = URI.parse(url)
    uri.scheme == "https" and uri.host in @preview_hosts and is_nil(uri.userinfo) and uri.port == 443
  end

  get "/diagnostics/ping" do
    host = Map.get(conn.params, "host", "")
    if Regex.match?(@host_shape, host) do
      {out, _status} = System.cmd("ping", ["-c", "1", "--", host])
      send_resp(conn, 200, out)
    else
      send_resp(conn, 400, "")
    end
  end

  get "/notes/preview" do
    url = Map.get(conn.params, "url", "")
    with true <- allowed_preview?(url),
         {:ok, %{body: body}} <- HTTPoison.get(url, [], follow_redirect: false) do
      send_resp(conn, 200, Integer.to_string(byte_size(body)))
    else
      _ -> send_resp(conn, 400, "")
    end
  end

  match _ do
    send_resp(conn, 404, "")
  end
end
