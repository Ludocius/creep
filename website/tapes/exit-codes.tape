# Exit codes as a CI gate: 1 on a blocking finding, 2 on a usage error,
# 0 once the findings are accepted risks in the baseline.
# make gifs renders it to static/gifs/exit-codes.gif.
Output static/gifs/exit-codes.gif
Source tapes/common.tape

# Consent and calibrate once, off camera.
Hide
Type "source tapes/setup.sh && creep doctor >/dev/null 2>&1; creep scan >/dev/null 2>&1; clear"
Enter
Sleep 1s
Type "y"
Enter
Wait
Show

Type "# CI reads one thing: the exit code. 0 ok, 1 gate, 2 usage, 3 model, 4 incomplete."
Enter
Sleep 2s
Type `creep scan 2>&1 | grep -E '^(gate|findings|  sink)'; echo "exit code: ${PIPESTATUS[0]}"`
Enter
Wait
Sleep 6s
Type "# 1: the pr gate (probable:critical) blocks on a probable critical finding."
Enter
Sleep 2.5s

Type "# A bad flag value is a usage error, never a silent pass:"
Enter
Sleep 1s
Type `creep scan --stability 9; echo "exit code: $?"`
Enter
Wait
Sleep 4s
Type "clear"
Enter

Type "# After review, record each finding as an accepted risk that expires."
Enter
Sleep 1s
Type `creep accept sink-2 --expires 30d --reason "demo: fix tracked in the issue tracker"`
Enter
Wait
Type `creep accept sink-4 --expires 30d --reason "demo: fix tracked in the issue tracker"`
Enter
Wait
Sleep 3s
Type `creep scan --baseline creep-baseline.json 2>&1 | grep -E '^(gate|findings|  sink)'; echo "exit code: ${PIPESTATUS[0]}"`
Enter
Wait
Sleep 7s
Type "clear"
Enter

Type "# In GitHub Actions the creep Action fails the job on every exit code but 0."
Enter
Sleep 1s
Type "cat .github/workflows/creep.yml"
Enter
Wait
Sleep 9s
