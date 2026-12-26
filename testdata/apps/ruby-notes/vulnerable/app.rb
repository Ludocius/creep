# Notes service.
#
# Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

require "json"
require "sinatra"

UPLOAD_DIR = "/srv/uploads"

get "/diagnostics/ping" do
  host = params["host"].to_s
  ok = system("ping -c 1 #{host}")
  content_type :json
  { ok: ok }.to_json
end

get "/attachments" do
  name = params["name"].to_s
  path = File.join(UPLOAD_DIR, name)
  halt 404 unless File.file?(path)
  File.read(path)
end
