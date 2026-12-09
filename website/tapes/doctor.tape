# Where the model is configured, config explain, then creep doctor.
# make gifs renders it to static/gifs/doctor.gif.
Output static/gifs/doctor.gif
Source tapes/common.tape

# Consent to the stub model once, off camera: the consent tape shows it.
Hide
Type "source tapes/setup.sh && creep doctor >/dev/null 2>&1; clear"
Enter
Sleep 1s
Type "y"
Enter
Wait
Show

Type "# The model is set in YOUR config, never in the scanned repository's creep.yaml."
Enter
Sleep 1.5s
Type "cat ~/.creep/config.yaml"
Enter
Wait
Sleep 4s

Type "# config explain: every effective value and the layer it came from."
Enter
Sleep 1s
Type "creep config explain"
Enter
Wait
Sleep 7s
Type "clear"
Enter

Type "# doctor: the tool canary, two synthetic model probes with no repository text,"
Enter
Type "# and the sandbox runtime. It also prints the consent key a CI policy needs."
Enter
Sleep 1.5s
Type `creep doctor; echo "exit code: $?"`
Enter
Wait
Sleep 9s
