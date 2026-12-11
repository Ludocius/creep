# A first scan of a small demo app, the report and creep why.
# make gifs renders it to static/gifs/first-scan.gif.
Output static/gifs/first-scan.gif
Source tapes/common.tape

# Consent and calibrate once, off camera (the consent tape shows the prompt),
# so the scan below spends no screen time on calibration's task calls.
Hide
Type "source tapes/setup.sh && creep doctor >/dev/null 2>&1; creep scan >/dev/null 2>&1; rm -rf .creep; clear"
Enter
Sleep 1s
Type "y"
Enter
Wait
Show

Type "# A small Flask app with three routes. Can you spot the two bugs?"
Enter
Sleep 1s
Type "cat -n app.py | sed -n 11,31p"
Enter
Wait
Sleep 8s
Type "clear"
Enter

Type "# estimate: what a scan would send, without calling a model."
Enter
Sleep 1s
Type "creep estimate 2>&1 | head -n 6"
Enter
Wait
Sleep 6s
Type "clear"
Enter

Type "# scan: calibrate the model, discover, plan, read, report. Reports go to .creep/."
Enter
Sleep 1.5s
Type "creep scan"
Enter
Wait
Sleep 10s
Type "clear"
Enter

Type "# The Markdown report, for people. report.json and report.sarif are for tools."
Enter
Sleep 1s
Type "head -n 24 .creep/report.md"
Enter
Wait
Sleep 9s
Type "clear"
Enter

Type "# why: the evidence behind one finding (line 11 is the route, 15 the sink)."
Enter
Sleep 1s
Type "creep why sink-2"
Enter
Wait
Sleep 3s
Type "sed -n 11,15p app.py"
Enter
Wait
Sleep 7s
