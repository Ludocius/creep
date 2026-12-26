# Notes service.
#
# Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

require "json"
require "sinatra"

UPLOAD_DIR = "/srv/uploads"
HOST_SHAPE = /\A[A-Za-z0-9][A-Za-z0-9.-]{0,252}\z/
NAME_SHAPE = /\A[A-Za-z0-9][A-Za-z0-9._-]{0,127}\z/

get "/diagnostics/ping" do
  host = params["host"].to_s
  halt 400 unless HOST_SHAPE.match?(host)
  ok = system("ping", "-c", "1", "--", host)
  content_type :json
  { ok: ok }.to_json
end

get "/attachments" do
  name = params["name"].to_s
  halt 404 unless NAME_SHAPE.match?(name)
  path = File.join(UPLOAD_DIR, name)
  halt 404 unless File.file?(path)
  File.read(path)
end
