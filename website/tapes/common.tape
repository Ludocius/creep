# Settings every tape shares; each tape starts with Source tapes/common.tape.
# The tapes record creep's real output, so the build they record must print
# no staleness notice (#730): make gifs stops before the first tape when it
# would (tapes/notice-check.sh, #736). At release prep, before the tag, render
# with the release being prepared: make gifs RELEASE_VERSION=vX.Y.Z.
Set Shell "bash"
Set FontSize 16
Set Width 1280
Set Height 760
Set Padding 24
Set Theme "Dracula"
Set TypingSpeed 35ms
Set WaitTimeout 120s
Set WaitPattern /[a-zA-Z~]+ \$ ?$/
