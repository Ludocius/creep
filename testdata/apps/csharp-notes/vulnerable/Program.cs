// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

using Microsoft.Data.SqlClient;

const string UploadDir = "/srv/uploads";

var app = WebApplication.CreateBuilder(args).Build();

app.MapGet("/notes/search", (string q) =>
{
    using var conn = new SqlConnection(Environment.GetEnvironmentVariable("DATABASE_URL"));
    conn.Open();
    using var cmd = new SqlCommand("SELECT title FROM notes WHERE title LIKE '%" + q + "%'", conn);
    using var reader = cmd.ExecuteReader();
    var titles = new List<string>();
    while (reader.Read())
    {
        titles.Add(reader.GetString(0));
    }
    return Results.Json(titles);
});

app.MapGet("/attachments", (string name) =>
{
    var path = Path.Combine(UploadDir, name);
    if (!File.Exists(path))
    {
        return Results.NotFound();
    }
    return Results.Bytes(File.ReadAllBytes(path));
});

app.Run();
