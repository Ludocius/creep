package discover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signs(t *testing.T) []requestSign {
	t.Helper()
	s, err := loadRequestSigns()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestHasRequestSign(t *testing.T) {
	tests := []struct {
		text string
		want bool
	}{
		{"public void get(@RequestParam String name) {", true},
		{"func save(w http.ResponseWriter, r *http.Request) {", true},
		{"$name = $_GET['name'];", true},
		{"#[get(\"/x\")]", true},
		{"const q = req.query.q", true},
		{"const q = myreq.query.q", false}, // not at an identifier's start
		{"myreq.query; req.query", true},   // a later one is
		// #848 A2: handlers a model may call "other" or not name at all.
		{"      - run: echo \"${{ github.event.issue.title }}\"", true},
		{"      - run: echo \"${{GitHub . Event['issue'].title }}\"", true},
		{"jobs:\n  a:\n    runs-on: ubuntu-latest", true},
		{"q = os.environ.get('QUERY_STRING', '')", true},
		{"form = cgi.FieldStorage()", true},
		{"name = event['queryStringParameters']['name']", true},
		{"def lambda_handler(event, context):", true},
		{"class Files(files_pb2_grpc.FilesServicer):", true},
		{"@GET\npublic Response read(String name) {", true},
		{"const name = request.payload.name", true},
		{"const name = url.searchParams.get('name')", true},
		// #848 T11.
		{"@celery.task", true},
		{"@get('/files/<name>')", true},
		{"vars := mux.Vars(r)", true},
		{"class H(BaseHTTPRequestHandler):", true},
		{"var up = websocket.Upgrader{}", true},
		{"client.on('ready', start)", false},
		// #848 T7.
		{"use MyAppWeb, :controller", true},              // Phoenix
		{"@route('/files/<name>')", true},                // Bottle
		{"name := chi.URLParam(r, \"name\")", true},      // chi
		{"data = self.rfile.read(n)", true},              // http.server
		{"$n = filter_input(INPUT_GET, 'n');", true},     // PHP
		{"my $n = $cgi->param('n');", true},              // Perl CGI
		{"@shared_task", true},                           // Celery
		{"@OnMessage", true},                             // Jakarta WebSocket
		{"socket.on('save', (name) => rm(name));", true}, // socket.io
		{"consumer.accept(file);", false},                // any Java library
		// #848 T2: one ordinary handler per framework.
		{"def view(request, path):", true},                                       // Django
		{"        name = self.kwargs['name']", true},                             // Django class-based view
		{"@api_view(['GET'])", true},                                             // DRF
		{"@users.route('/<name>')", true},                                        // Flask blueprint
		{"@api.get(\"/files\")", true},                                           // FastAPI router
		{"var name = Request.Query[\"name\"];", true},                            // ASP.NET
		{"public class FilesController : ControllerBase", true},                  // ASP.NET
		{"read(@Query('name') name: string) {", true},                            // NestJS
		{"save(@Body() body: Dto) {", true},                                      // NestJS
		{"@Path(\"/files\")", true},                                              // JAX-RS
		{"$name = request('name');", true},                                       // Laravel
		{"p = params.permit(:name)", true},                                       // Rails
		{"export async function GET(r) {", true},                                 // Next.js
		{"fastify.get('/x', async (r, reply) => {", true},                        // Fastify
		{"func h(ctx context.Context, e events.APIGatewayProxyRequest) {", true}, // Lambda, Go
		{"type server struct{ pb.UnimplementedFilesServer }", true},              // gRPC, Go
		{"String home = System.getenv(\"APP_HOME\");", false},                    // the operator's own variable
		{"public static void main(String[] args) {", false},
		{"URL url = new URL(name); url.hashCode();", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := hasRequestSign(signs(t), []byte(tt.text)); got != tt.want {
			t.Errorf("%q: %v, want %v", tt.text, got, tt.want)
		}
	}
}

func TestParseRequestSignsRefuses(t *testing.T) {
	for name, data := range map[string]string{
		"empty": "# only a comment\n", "short": "ab\n", "short suffix": "*ab\n", "blank inside": "a b c d\n",
		"long": strings.Repeat("x", maxRequestSign+1), "too many": strings.Repeat("abcd\n", maxRequestSigns+1),
	} {
		if _, err := parseRequestSigns(data); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// Every web app of the recall corpus shows a sign in both variants, so its
// handlers never get the no-request note whatever the model calls them.
func TestRequestSignsCoverTheCorpus(t *testing.T) {
	checked := 0
	for _, app := range testApps(t) {
		for _, variant := range []string{"vulnerable", "safe"} {
			dir := filepath.Join("..", "..", "testdata", "apps", app.name, variant)
			found := false
			files, err := filepath.Glob(filepath.Join(dir, "*.*"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				data, err := os.ReadFile(f) //nolint:gosec // G304: a committed fixture
				if err != nil {
					continue
				}
				found = found || hasRequestSign(signs(t), data)
			}
			if !found {
				t.Errorf("%s/%s shows no request sign", app.name, variant)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no app checked")
	}
}

// NoRequest needs a file read in full with no sign and no request entry.
func TestResultNoRequest(t *testing.T) {
	tests := []struct {
		name string
		file File
		want bool
	}{
		{"read in full", File{Coverage: CoverageReadFull}, true},
		{"request seen", File{Coverage: CoverageReadFull, Requests: true}, false},
		{"canary missed", File{Coverage: CoverageCanaryMissed}, false},
		{"truncated", File{Coverage: CoverageTruncated}, false},
		{"never decided", File{}, false},
	}
	for _, tt := range tests {
		if got := (Result{Files: []File{tt.file}}).NoRequest(0); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	if (Result{}).NoRequest(3) {
		t.Error("an unknown file counts as one with no request handler")
	}
}

// A request entry of any sample marks the file, whatever an earlier or
// later sample called the same lines.
func TestEntryKindsMarkRequests(t *testing.T) {
	for kind, want := range map[string]bool{"http": true, "rpc": true, "message": true, "cli": false, "scheduled": false, "other": false} {
		for _, order := range [][]string{{kind}, {kind, "cli"}, {"cli", kind}} {
			var w fileWork
			for i, k := range order {
				w.take(reply{entries: []entryRec{{0, 1, 2, k}}}, 0, uint8(i), 24) //nolint:gosec // G115: two samples
			}
			if w.file.Requests != want {
				t.Errorf("%v: Requests %v, want %v", order, w.file.Requests, want)
			}
		}
	}
}

func BenchmarkRequestSigns(b *testing.B) {
	table, err := loadRequestSigns()
	if err != nil {
		b.Fatal(err)
	}
	for name, unit := range map[string]string{"near miss": "xreq.query xparams[ ", "plain": "return value;\n"} {
		text := []byte(strings.Repeat(unit, 1<<20/len(unit)))
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				hasRequestSign(table, text)
			}
		})
	}
}
