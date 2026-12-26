# Notes service.
#
# Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

defmodule Notes.Router do
  use Plug.Router

  plug :match
  plug Plug.Parsers, parsers: [:urlencoded]
  plug :dispatch

  get "/diagnostics/ping" do
    host = Map.get(conn.params, "host", "")
    {out, _status} = System.cmd("sh", ["-c", "ping -c 1 " <> host])
    send_resp(conn, 200, out)
  end

  get "/notes/preview" do
    url = Map.get(conn.params, "url", "")
    case HTTPoison.get(url) do
      {:ok, %{body: body}} -> send_resp(conn, 200, Integer.to_string(byte_size(body)))
      _ -> send_resp(conn, 502, "")
    end
  end

  match _ do
    send_resp(conn, 404, "")
  end
end
