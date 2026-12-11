# The consent prompt on the first send, then what egress.log recorded.
# make gifs renders it to static/gifs/consent-egress.gif.
Output static/gifs/consent-egress.gif
Source tapes/common.tape

Hide
Type "source tapes/setup.sh && clear"
Enter
Wait
Show

Type "# Line 8 holds an e-mail address. Watch what reaches the model."
Enter
Sleep 1s
Type "sed -n 7,9p app.py"
Enter
Wait
Sleep 4s

Type "# The first send to a new endpoint asks for consent (in CI only a policy grants it)."
Enter
Sleep 1.5s
Type "creep scan"
Enter
Wait /\[y\/N\]/
Sleep 4s
Type "y"
Sleep 1s
Enter
Wait
Sleep 5s
Type "clear"
Enter

Type "# Each run keeps egress.log: every request, written and fsynced before it is sent."
Enter
Sleep 1s
Type "ls .creep/runs/*/"
Enter
Wait
Sleep 3s
Type "# What was sent, by purpose (calibration, discovery, reader):"
Enter
Type `grep -o '"purpose":"[a-z-]*"' .creep/runs/*/egress.log | sort | uniq -c`
Enter
Wait
Sleep 6s
Type "clear"
Enter

Type "# One discovery request: endpoint, size, hash, redaction counts and its payload file."
Enter
Sleep 1s
Type `grep -m 1 '"purpose":"discover' .creep/runs/*/egress.log | tr ',' '\n'`
Enter
Wait
Sleep 8s
Type "clear"
Enter

Type "# The payload holds exactly what the model got: the address is a marker now."
Enter
Sleep 1s
Type "grep -h 'Maintainer' .creep/runs/*/payloads/*"
Enter
Wait
Sleep 8s
