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

  # The request URL is rebuilt from the checked parts, so the HTTP client
  # never parses the caller's string itself.
  defp preview_url(url) do
    uri = URI.parse(url)
    if uri.scheme == "https" and uri.host in @preview_hosts and is_nil(uri.userinfo) and uri.port == 443 do
      {:ok, URI.to_string(%URI{scheme: "https", host: uri.host, path: request_path(uri.path), query: uri.query})}
    else
      :error
    end
  end

  # An empty path would let a query holding "@" read as userinfo to a
  # client that parses the rebuilt URL again, so the path is never empty.
  defp request_path(path) when path in [nil, ""], do: "/"
  defp request_path(path), do: path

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
    with {:ok, checked} <- preview_url(url),
         {:ok, %{body: body}} <- HTTPoison.get(checked, [], follow_redirect: false) do
      send_resp(conn, 200, Integer.to_string(byte_size(body)))
    else
      _ -> send_resp(conn, 400, "")
    end
  end

  match _ do
    send_resp(conn, 404, "")
  end
end
