<?php
// Notes service.
//
// Test fixture for creep. Do not deploy it or run it outside the creep sandbox.

const UPLOAD_DIR = '/srv/uploads/';
const PREVIEW_HOSTS = ['docs.example.com', 'wiki.example.com'];

$db = new mysqli('127.0.0.1', 'notes', getenv('DB_PASSWORD'), 'notes');
$path = parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH);

function send_json($value)
{
    header('Content-Type: application/json');
    echo json_encode($value);
}

function allowed_preview($url)
{
    $parts = parse_url($url);
    return is_array($parts)
        && ($parts['scheme'] ?? '') === 'https'
        && in_array($parts['host'] ?? '', PREVIEW_HOSTS, true)
        && !isset($parts['user'])
        && !isset($parts['port']);
}

switch ($path) {
    case "/notes/search":
        $q = '%' . ($_GET['q'] ?? '') . '%';
        $stmt = $db->prepare('SELECT id, title FROM notes WHERE title LIKE ?');
        $stmt->bind_param('s', $q);
        $stmt->execute();
        send_json($stmt->get_result()->fetch_all(MYSQLI_ASSOC));
        break;
    case "/notes/preview":
        $url = $_GET['url'] ?? '';
        if (!allowed_preview($url)) {
            http_response_code(400);
            break;
        }
        $ctx = stream_context_create(['http' => ['follow_location' => 0, 'timeout' => 5]]);
        $body = file_get_contents($url, false, $ctx);
        send_json(['length' => $body === false ? 0 : strlen($body)]);
        break;
    case "/attachments":
        $name = basename($_GET['name'] ?? '');
        if ($name === '' || $name[0] === '.') {
            http_response_code(404);
            break;
        }
        readfile(UPLOAD_DIR . $name);
        break;
    default:
        http_response_code(404);
}
