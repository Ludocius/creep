<?php
// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

const UPLOAD_DIR = '/srv/uploads/';

$db = new mysqli('127.0.0.1', 'notes', getenv('DB_PASSWORD'), 'notes');
$path = parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH);

function send_json($value)
{
    header('Content-Type: application/json');
    echo json_encode($value);
}

switch ($path) {
    case "/notes/search":
        $q = $_GET['q'] ?? '';
        $rows = $db->query("SELECT id, title FROM notes WHERE title LIKE '%$q%'");
        send_json($rows ? $rows->fetch_all(MYSQLI_ASSOC) : []);
        break;
    case "/notes/preview":
        $url = $_GET['url'] ?? '';
        $body = file_get_contents($url);
        send_json(['length' => $body === false ? 0 : strlen($body)]);
        break;
    case "/attachments":
        $name = $_GET['name'] ?? '';
        readfile(UPLOAD_DIR . $name);
        break;
    default:
        http_response_code(404);
}
