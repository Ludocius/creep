package redact

// This file holds no code. It keeps the Detection limits that doc.go
// summarizes, so a fix that adds a limit does not push doc.go past the
// file size cap (#575).
//
// Detection limits: what follows is not masked, or not always. Each needs a
// secret written in a shape no rule knows, mostly on purpose by whoever wrote
// the code; covering it would mask large amounts of ordinary code or cost a
// pass per shape.
//   - Concatenated tokens: a token built from pieces ("ghp_" + "abc...",
//     adjacent literals, a join or format call) is matched piece by piece,
//     and a piece is masked only if it matches a rule alone. After a
//     credential key each literal is judged with the key's rule (#538),
//     joined by "+", ".", "&" or "||", in parentheses or after a type
//     annotation (#549), or by the operators and in the forms of the next
//     item (#556), but a piece with no key, a piece shorter than the
//     rule's shape, a concatenation through a variable or over more than
//     one line break is not joined. Joining literals would need a pass per language's syntax
//     over ordinary code. Under a generic word, a literal of a
//     concatenation of two or more literals that are not blank is sent
//     when it reads as prose or a URL (#547), but only under a key that
//     names text (textKey, #683): every name in the key that holds a
//     credential word has a word for a message, a label, a note, help or
//     a URL after its last credential word (keyLabel, apiBaseUrl,
//     cfg['token_hint']), among the words before a first "for" or "of"
//     (error_message_for_key). Under any other key (token, apiKey,
//     cfg['token'], and link_token, urlSigningKey, tokenText or
//     key_for_url, where the word only qualifies the credential or says
//     what it is for) a joined literal is judged as a single one, so a
//     passphrase of common words is masked wherever it stands in the run
//     (cfg['token'] = "<passphrase>" + "-v2", apiKey = "team-" +
//     "<passphrase>"), and so is a prose line of 10 bytes or more there.
//     A passphrase under a key that names text is still sent. A single
//     literal is judged as before, and so is the last literal with a
//     letter or digit of each run in a subscript or a comparison
//     (v0.10.0 release pentest P1), as v0.9.0 judged it, under a text key
//     too: there a prose, URL or note literal is sent only before it.
//     Prose is two words or more, each a word or a number, with
//     punctuation around them ("Enter to continue"). A URL or path
//     ("api.example.com/v1") is judged whole, and no segment of it of 10
//     bytes or more may be hex digits and dashes alone. In both, every run
//     of 10 bytes or more is made of common words, one of four letters or
//     more at least, lowercase words of up to three letters, numbers of up
//     to five digits and versions (v1). A token cut into such words in one
//     of these literals (a passphrase of common words, "/v1/" + "ab/cd/ef")
//     is sent too under a key that names text, but not as the last
//     literal of a subscript's or a comparison's run.
//     Such a joined literal is also sent as a note (#608), under a key
//     that names text only:
//     prose whose other words are English function words the common words
//     miss (except, though) or dotted names of lowercase words with no
//     digit (database.max_tokens), every word of which is common or a
//     credential word (#738). That bound is measured, not proven: 0 of
//     465,000 random dotted tokens of 10 to 40 bytes were sent
//     (TestConfigNameSparesNoDottedToken). A name made only of common
//     words is still spared, as on main (the.and.max_tokens), as a
//     passphrase of common words is in prose; and a word-like secret
//     under 10 letters beside a note word is, as it is beside a common
//     word. A name with one word outside them is masked, so the literal
//     of report.estimatedTokensNote that names budget.max_tokens is masked
//     again, as before #631 ("budget" is no common word): the one
//     allowance that read it as a note
//     also sent a random dotted token (fit.ataebluz.max_tokens) that main
//     masked (#738; AC1 of #608 allows a masked note). A note in a literal
//     nothing joins keeps its verdict
//     (str("Set database.max_tokens …") stays masked), and so does the
//     first literal of a compound assignment continued on the next line,
//     which the assignment detectors read alone.
//   - Assignment forms (#556): after a credential key, the literals of a
//     T-SQL or Visual Basic declaration with a size or "As"
//     (DECLARE @token NVARCHAR(100) = '...'), a compound assignment (+=,
//     ++=, .=, &=, ~=), a literal with a prefix (u8, L, U, N, E, $, b, f,
//     r, u) or a verbatim one ($@"...", @$"..."), the operators "..", "~",
//     "<>", "++", "&&", "??", "?:" and "or", a fallback after a value that
//     is not a literal (os.getenv("X") || "..."), a conversion call
//     (str, String, String::from, new String, []byte, bytes, Secret...,
//     Secure..., Some, Ok, from), a heredoc and a concatenation continued
//     on the next line are judged as a concatenation is. Under a generic
//     word, a literal of these forms that reads as prose or a URL is sent
//     even alone, since no rule judged these forms before; joined to
//     another, only under a key that names text (#683). A lone one is
//     also sent when no run of 10 bytes or more lies between its blanks
//     and interpolations and one of its runs holds an ASCII character
//     outside the generic rule's value classes (word characters, ".", "="
//     and "-", or "+" and "/" after a leading letter or digit), as that
//     rule sends it after a plain "=" (#612: f"tenant:{tenant_id}:settings",
//     String::from("Hello, world!"), a heredoc's SQL first line). So a
//     secret of short runs with such a character is sent there, as after
//     a plain "=" (a seed phrase ending in "!", a password such as
//     P@ss#123); one of short runs and nothing else stays masked (auditor
//     A1 on #625). Two shapes are masked whatever their runs, after a
//     plain "=", ":" or "=>" too and joined or not (#627): a seed phrase,
//     12 words or more of 3 to 8 lowercase letters with none of the English
//     function words the BIP39 list leaves out, and a credential after
//     "Bearer" or "Basic" with a digit or punctuation that is no
//     placeholder ({x}, $X, <x>, %s, API_TOKEN, :x, realm=, a backslash).
//     Still sent: a seed phrase in capitals, with punctuation, split
//     across literals or lines, or in an unquoted value (.env, YAML); a
//     credential of letters, "_", "-" and "." alone (Bearer abcdefghi),
//     split from its scheme ("Bearer " + "<value>") or unquoted; and a short
//     password with "@", "#" or "!" (T1 on #625): that shape is also
//     code's (Net::HTTP2, MyApp@1.2, item#3 under a key word), and most
//     files hold "@" or "#", so no gate would keep its pass cheap. A lone
//     literal with a longer run is masked even where that rule sends it
//     after a plain "=" ("+ab/cd...", "ab:cd!..."): a random key may hold
//     those characters, so these forms cannot take the rule's verdict
//     whole. Still sent: a declaration with neither a size nor "As"
//     (DECLARE @token sysname = '...'), a call not in that list, whose
//     argument is a name far more often (getenv("API_TOKEN")), a
//     fallback after nested parentheses, over 128 bytes or after more
//     than six calls, subscripts or methods
//     (a.b("x").c("y").d("z").e("w") || "..."), a heredoc's lines after its
//     first, a continued concatenation's lines after its second, with more
//     than three literals or one over 128 characters on its first line, or
//     after a union annotation (let token: string | undefined = "a" +), and an
//     escaped and a raw reading mixed past a literal that neither reading
//     closes before an operator or the value's end. "&&", "??", "?:" and
//     "or" put an alternative after a literal, so each side is judged
//     alone and a prose or URL literal is spared only inside its own
//     concatenation (#547).
//   - Escapes and raw literals (#548): a literal ends at its first
//     unescaped quote; a concatenation with a backslash before a quote is
//     also read as raw literals (Go, Rust, Visual Basic, SQL), and C#
//     @"..." is read raw. A Rust r#"..."# literal is not. In a single
//     literal after a plain generic key, which the generic rule reads only
//     up to its first backslash, the parts around its escaped quotes, of
//     any quote kind, are judged: the text before the first one
//     ("<value>\"x"), and the text after the last one ("a\"<value>") or,
//     when only blanks, punctuation (; , . : ) ! ? '), an escaped "\n",
//     "\t", "\0" or backslash follow it, the value between the last two
//     ("\"<value>\";", '\"<value>\"'). A part is judged only when it reads
//     as one token, with no blank, brace, bracket or angle bracket (#553);
//     a dotted code path or a host and port there (\"user.profile.set2\",
//     \"api.example.com:8080\", T10 on #559) is still masked, so no value
//     masked before #565 is sent now. Since #565 a value in escaped quotes
//     that reads as an item of a list is judged too, the last one when
//     filler follows it ("\"a\" \"<value>\" \"b\"", "\"a\"; \"b\"; \"<value>\";"):
//     the list starts at the first pair, or after a "," or "(", and its
//     items are separated by blanks, ",", ";", "|", an escaped "\r", "\n"
//     or "\t". Not read: a list opened by "[" (its first item, as in
//     "[\"<value>\", \"b\"]", and every item when blanks alone separate
//     them), and a list after a JSON key or after prose; they hold names
//     far more often. Such an item, and a value under its own credential
//     name below, is left out when it names code (codeLike: a dotted path,
//     a host and port, an algorithm name such as aes128-ctr or a domain
//     and path of lowercase words, each word ending in digits at most, or
//     an identifier of words such as MyConfigKeyName1, whose words are
//     common English or code words, all but one from 16 bytes on, none a
//     credential word such as password, secret or token, with numbers of
//     at most five digits, and which is not hex digits and dashes alone,
//     nor holds a URL segment (between "/", ":", "?", "&", "=") of 10
//     bytes or more made of hex digits and separators only, which a URL
//     literal under a generic word may not hold either, #592).
//     Not one of 200,000
//     random tokens of each length from 10 to 40 bytes, alphanumeric,
//     letters, base64url or lowercase hex with dashes, nor of random
//     UUIDs, nor of 20,000 behind a host and path (#592), is left out
//     (#578), but a passphrase of common words is
//     (NewServerConfig42), since it is spelled as a code name is. Reading
//     the whole literal masked HTTP requests and JSON under key or auth in
//     this repository (4 of 5 new masks were wrong, #552), so JSON, markup
//     or prose in one literal under a generic key is sent when the key
//     word names the literal and not a pair inside it
//     (token = "{\"k\":\"<value>\"}", token = "\"Bearer <value>\""). So is
//     a header or attribute value, after "=" or ":", under a name that is
//     no credential (realm=\"<value>\", Host: \"<value>\"\r\n,
//     c = \"<value>\";); under a credential name (token=\"<value>\",
//     X-Api-Key: \"<value>\", Authorization: Bearer \"<value>\") it is
//     judged with that name's rule (#565), except, under a generic word, a
//     plain word, a regex or a code name, a config key name far more often
//     (<add key=\"DbPassword\"/>, key=\"github.com/foo/bar\"). Also sent:
//     a value followed by "\r" (an HTTP header line), "]" or "}" (a JSON
//     array or object: masking it would mask every list of names under a
//     key word) or "-" or "/" (a path or URL); a value after a word when
//     filler follows it (path \"<value>\";), and a list after prose
//     (say \"a\" \"<value>\";); an unquoted word between quoted ones
//     ("\"a\" <value> \"b\"", prose); a value among an odd count of
//     escaped quotes ("a\"<value>\"b\"c"), whose pairs cannot be told
//     apart; and a "\x00" or no-break space after a value. These are code
//     context far more often than a secret (T5 on #559, #565). Where a
//     literal is masked whole, its parts are also remembered alone, so a
//     later fragment with the bare token is masked.
//   - Escaped JSON in a literal (#554): a credential key inside it
//     (body = "{\"api_key\": \"<value>\"}") is judged as the same pair
//     unescaped is, whatever its quotes: escaped once or more, \' and \"
//     mixed, a hex, octal or Unicode escape (\x22, \x27, \x{22}, \042,
//     \u0022, \u{22}, \U00000022), an HTML entity encoded once or more
//     (&quot;, &#34;, &#x22;, &apos;, &amp;quot;, &amp;amp;quot;), or a
//     value in plain single quotes (\"api_key\": '<value>'), with blanks or
//     an escaped "\n" or "\t" around the ":" (#565). Not read: a value
//     with a quote, a backslash or "&" inside it (\"api_key\": \"ab\\ncd\"),
//     or a pair with an operator other than ":", since a quote would read
//     the code around a literal (\"token\":\"" + token + "\") as a value;
//     a URL-encoded quote (%22), which a value may hold, so the value would
//     run to the last one on the line; an entity without its ";"
//     (&quot), which HTML allows only in some places; and a key split by an
//     escape (api\_key), which no rule reads in plain JSON either.
//   - Short values: values of fewer than 8 bytes (minSweepLen) are masked
//     where a rule matches them, but not re-masked where they show up later
//     without their key, since a short value occurs inside ordinary words.
//   - AWS ordering: a bare 40-character AWS secret key is masked only when an
//     access key id is in the same Redact input or File call. If the id only
//     comes in a later file, the secret has already been sent. Masking every
//     40-character base64 run would mask paths and identifiers of that length.
//     A secret key next to its usual name (aws_secret_access_key,
//     SecretAccessKey) is masked by the password and generic rules anyway.
//   - A format character at a token's edge next to a word character, plus
//     one inside the token ("word", U+200B, "AK", U+200B, "IA..."), gets past
//     a rule anchored on \b, such as the AWS key id: the original text has
//     the inner one, and the copy glues the token to the word. That reads
//     like a key glued to a word, which such a rule misses in plain text too.
//     Rules with no boundary (GitHub, Slack) still match. Telling an edge
//     from an inside character would take a third pass per shape.
//   - Other invisible or look-alike characters: only category Cf is removed.
//     Invisible characters outside it, such as variation selectors (U+FE0F,
//     U+E0100), the combining grapheme joiner (U+034F), the Mongolian free
//     variation selectors (U+180B), Khmer inherent vowels (U+17B4), Hangul
//     fillers (U+3164, U+115F), the braille blank (U+2800) and unusual
//     spaces, and homoglyphs (a Cyrillic er for the "p" of "ghp_") break a
//     rule, and so do encodings other than the separators doc.go lists
//     (Encoded separators).
//   - A value split from its key by other text (see Performance in doc.go).
//   - A compared value before its key ("…" == token, "…".equals(token)), or
//     in a triple-quoted literal; a key body in an array whose separator
//     holds more than four blanks on a side or a no-break space.
//   - Fragments only: a key body with no header or footer whose first line
//     follows an assignment prefix (KEY = "MIIE..., {"private_key": "...)
//     can leave that first line visible when Redact runs on a fragment cut
//     next to it (#190). File on the whole file masks it, and callers send
//     only File output (see Whole files in doc.go).
//   - Literals the password detector leaves next to code (#71), as main did
//     before it: the first argument of a lookup or getter
//     (getSecret("..."), d["..."], os.environ['...']), which is taken for the
//     name it reads; a value on a later line than its key or call
//     (os.environ.get(\n "X", "..."), password=(\n"..."), a line
//     continuation, YAML block scalars "|" and ">-", anchors and tags); a
//     literal after "#" or "//" outside a string, read as a comment
//     (cfg.Secret || this.#x || "..."); a literal glued to a kept value
//     (None"..."); a no-break space before "=", and curly quotes.
//   - A key the password detector does not name: pass = "...", a setter or
//     a pair of arguments (setPassword("..."), set("password", "...")), a
//     command-line option (--password ..., mysql -p'...'). Since the v0.2
//     release pentest a masked bare value also masks the literals after it
//     on its line (b"...", []byte("..."), PREFIX + "..."), and an XML
//     element or a key/value attribute pair named like a password is
//     masked (<password>...</password>, <add key="DbPassword" value="..."/>),
//     as are an element whose key or name attribute names one
//     (<entry key="password">...</entry>), the text on its own line or in
//     CDATA, and the key and value attributes in either order or on
//     separate lines. Still sent: a value on the lines after a bare one
//     (password = [ then "..." below), an XML value over 256 characters or
//     with a raw "<", and attributes more than three apart.
//   - A digit-free dotted passphrase that starts with one of the receivers
//     doc.go names for a bare password value (config.is.sparta,
//     env.monkey.island) reads as a config path and
//     is sent; the password and generic rules both keep it (#71).
//   - A value repeated in the same input: a value a rule finds only by its
//     context (a URL password, a key's value) and that shows up again
//     without that context later in the same Redact or File call is not
//     masked there, at any length. The sweep re-masks only values stored by
//     earlier calls, so the repeat is masked from the next call on.
