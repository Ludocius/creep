# Works with GNU make on Linux, macOS and Windows (Git Bash sh).

PKG     ?= ./...
# Per-package test timeout, set so a slow package fails with a clear message.
# test-shard.sh fails a go test process whose package takes over 60 % of it,
# -race included (#203, #607).
TEST_TIMEOUT ?= 10m
# Extra go test flags; CI passes -count=1 so no test result ever comes
# from a build cache (#495).
TESTFLAGS ?=
MODULE  := github.com/Ludocius/creep
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
# DATE is the HEAD commit time in Unix seconds, for the staleness notice (#730);
# a commit time, not the build time, keeps the build reproducible.
DATE    ?= $(shell git log -1 --format=%ct 2>/dev/null)
BUILDINFO := $(MODULE)/internal/buildinfo
# Characters allowed in version and commit; anything else is dropped so a tag
# name can never break out of the -ldflags quoting.
SAFE_CHARS := A-Za-z0-9._+-

ifeq ($(OS),Windows_NT)
EXE := .exe
endif
BIN := bin/creep$(EXE)

.PHONY: build test check check-shard shard-arg check-tests docs gifs fmt-check lint tidy vet test386 budget map map-check notices notices-check protections rulesets repo-settings repo-settings-check package-token command-usage-gemini clean

# VERSION and COMMIT reach the recipe through the environment, never as shell
# text, and are filtered to SAFE_CHARS before use.
build: export CREEP_VERSION = $(VERSION)
build: export CREEP_COMMIT = $(COMMIT)
build: export CREEP_DATE = $(DATE)
build:
	@v="$$(printf '%s' "$$CREEP_VERSION" | tr -cd '$(SAFE_CHARS)')"; \
	c="$$(printf '%s' "$$CREEP_COMMIT" | tr -cd '$(SAFE_CHARS)')"; \
	d="$$(printf '%s' "$$CREEP_DATE" | tr -cd '0-9')"; \
	set -x; go build -trimpath -ldflags "-s -w -X $(BUILDINFO).version=$${v:-dev} -X $(BUILDINFO).commit=$${c:-unknown} -X $(BUILDINFO).date=$${d}" -o $(BIN) ./cmd/creep

test:
	go test -timeout $(TEST_TIMEOUT) $(PKG)

# The two CI test jobs of each OS (#512) each run make check-shard with
# SHARD=1 or SHARD=2: one half of the static checks and one half of the go
# test run, so every static check runs in exactly one shard and make check
# runs them all. The default SHARD runs every test.
# .github/scripts/test-shard.sh splits the go test run and runs the serial
# internal/cli tests as several processes at once.
STATIC_1 := fmt-check lint tidy vet test386
STATIC_2 := budget map-check notices-check
SHARD ?= all

check: $(STATIC_1) $(STATIC_2) check-tests
# make check always runs every test: a SHARD exported in the environment,
# or given on the command line, never shrinks it.
check: override SHARD := all

check-shard: shard-arg $(STATIC_$(SHARD)) check-tests

# A SHARD other than 1 or 2 would run no static check: refuse it first.
shard-arg:
	@case "$(SHARD)" in 1|2) ;; *) echo "check-shard needs SHARD=1 or SHARD=2" >&2; exit 2 ;; esac

check-tests:
	@# -race needs cgo; Go disables cgo when no C compiler is found (common on Windows).
	@if [ "$$(go env CGO_ENABLED)" = "1" ]; then \
		echo "go test -race $(TESTFLAGS) -timeout $(TEST_TIMEOUT), shard $(SHARD)"; bash .github/scripts/test-shard.sh "$(SHARD)" -race $(TESTFLAGS) -timeout $(TEST_TIMEOUT); \
	else \
		echo "cgo disabled: running go test without -race, shard $(SHARD)"; bash .github/scripts/test-shard.sh "$(SHARD)" $(TESTFLAGS) -timeout $(TEST_TIMEOUT); \
	fi

fmt-check:
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "gofmt needed on:"; echo "$$out"; exit 1; fi

# CI lint is the required gate; running it here too catches a lint failure,
# such as the gocognit ratchet (#136), before the PR. Skipped, with a note,
# where golangci-lint is not installed (the CI test job).
lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		echo "golangci-lint run ./..."; golangci-lint run ./...; \
	else \
		echo "golangci-lint not installed: skipped; CI lint runs it"; \
	fi

# Fails when go.mod or go.sum differ from what go mod tidy would write, so a
# used dependency cannot hide behind a stale // indirect comment.
tidy:
	go mod tidy -diff

# GOARCH=386 keeps 32-bit builds compilable: an untyped constant above
# 2^31-1 in an int position fails there and nowhere else (#145).
vet:
	go vet ./...
	GOARCH=386 go vet ./...

# Runs the packages whose bounds depend on int width as 32-bit binaries:
# vet compiles them but cannot catch an int conversion that wraps at run
# time (a hostile git index count, a budget limit). amd64 Linux and Windows
# run 386 binaries natively; cgo is off, as cross builds need.
test386:
	CGO_ENABLED=0 GOARCH=386 go test $(TESTFLAGS) -timeout $(TEST_TIMEOUT) ./internal/gitindex/ ./internal/gateway/

# Dependency allowlist, network/exec import rules, architecture layer table,
# non-Go sources and workspace files, module and binary caps,
# workflow pinning, agent-loop policy phrases; then file length (400 lines
# for .go files, CI scripts and workflows) and README length (160 lines;
# details live in the wiki) in internal/tools/filecaps.
budget:
	go run ./internal/tools/budget
	go run ./internal/tools/linkcheck
	go run ./internal/tools/filecaps
	go run ./internal/tools/doclint

# Billed tokens of the gemini preset's calls, numbers only (#560): run creep
# scans with the gemini preset first, then this with the same
# GEMINI_CLI_HOME as model.env and GEMINI_CLI_VERSION set to the CLI version
# that ran (gemini --version). It reads that home's session records only;
# no key, network or process. Then add a gemini row to
# TestCommandChargeCoversRecordedBills (internal/gateway).
command-usage-gemini:
	go run ./internal/tools/commandusage -home "$(GEMINI_CLI_HOME)" -cli "$(GEMINI_CLI_VERSION)" -out internal/gateway/testdata/command_usage/gemini.csv

# docs/map.md: every package with its doc.go first sentence and its layer.
map:
	go run ./internal/tools/pkgmap

# THIRD_PARTY_NOTICES (#639): the licenses, copyright lines and NOTICE files
# of the Go distribution and every module linked into cmd/creep for a release
# target, shipped in every release archive. Run after a dependency or Go
# toolchain change that moves a license.
notices:
	go run ./internal/tools/notices

# Fails when THIRD_PARTY_NOTICES differs from what make notices would write.
notices-check:
	go run ./internal/tools/notices -check

# Fixed protections (#17): one test per protection, each with a broken fixture
# that proves it can fail, and the holistic --replay run (architecture.md §9).
# make check runs them too; CI runs this target as the required protections job,
# with a bounded fuzz run on top. internal/tools/budget checks every name exists.
PROTECTION_TESTS := FuzzScanSendsNoSecret|TestScanProtectionsCatchBrokenPath|TestScanSendsOnlyRedactedFragments|FuzzRedactSecrets|FuzzFile|TestEveryCallLogged|TestToolCanaryProtection|TestInputCarriesNoText|TestTextCapableCatchesText|TestTextGuardsMatch|TestSignalCarriesNoText|TestNetImportFailsBudget|TestGatewaySubpackagesNetReach|TestHolisticReplayProtections|TestHolisticCatchesBrokenRun|TestEveryContainerIsHardened|TestHardeningCheckCatchesWeakenedRun|TestMountRefusesHostPaths|TestOperatorProxiesNeverReachContainers|TestRunRefusesImageVolumes|TestCanaryLeakAbortsRun|TestNoPortPublished|TestDatabaseMountsNoHostPath|TestBuildIsOffline|TestBuildCheckCatchesWeakenedBuild|TestBuildRefusesEscapes|TestBuildContextLeavesSecretsOut|TestDockerfileBypassesRefused|TestStageReferencesOnlyEarlierStages|FuzzCheckDockerfile|TestOracleCatchesOldCheck|TestHasOnBuild|TestBaseImageProblem|TestBuildFailureNeverFailsScan|TestBuildUsesScanFiles|TestBuildOnlyWhenEnabled|TestCtrlCClosesTheSandbox|TestCtrlCWhileStagingIsInterrupted|TestVerificationReasonsClosed|TestModelCannotLowerRisk|TestModelCannotRemoveCandidate|TestMissingCanaryIsIncomplete|TestCanaryWindowIsBounded|TestCanaryWindowExitCodes|TestInvalidReplyIsParseFailed|TestMissingOrNullKeyIsParseFailed|TestCapMarksTruncated|TestTruncatedReplyIsCountedRetry|TestCutOffDiscoveryIsTruncated|TestDoctorCommandProbes|TestCanaryNeverReachesResult|TestTripwireRecall|TestMissedCanaryIsIncomplete|TestModelOutputNeverLowersCandidates|TestScanEvaluatesAnyLanguage|TestExchangeRunsOnlyInRunner|TestRunnerAnswerCannotBeForged|TestInvalidPoCRejectedBeforeRun|TestModelCannotPickHost|FuzzBuiltRequestStaysOnApp|TestOraclesCannotBeFaked|TestStatusNeverVerifies|TestRunsAreIndependent|TestAppCanaryPlanted|TestNoTransportSeamExported|TestLeakGuardCatchesEveryShape|TestSendWithoutConsent|TestUnknownHeaderRefused|TestPromptDeadline|TestStoreDirMustBePlain|TestStoreDirCheckedOnRead|TestRelativeStorePathRefused|TestInCI|TestNoVerifiedFromZeroRuns|TestBundleIsScrubbed|TestPoCRateChecked|TestZeroRunsStayProbable|TestBundleHoldsNoSecret|TestReproduceNeedsNoModel|TestBundleMasksSessions|FuzzMaskCredentials|TestPoCReplayMissStops|TestFingerprintGolden|TestBaselineFileRejectsHostile|TestBaselineErrorsQuoteNoValue|TestBaselineSuppressesOnlyExactLiveMatch|TestBaselineWriteNeedsFullRun|TestSuppressionChecked|TestSuppressionInEveryFormat|TestReadJSONChecksSuppression|TestScanRefusesHostileBaseline|TestBaselineNeverHidesIncomplete|TestBaselineLinkRefused|TestAcceptRefuses|TestSliceSinkIsRedactedSinkLine|TestAnchorIgnoresLine|TestBaselineDirLinkRefused|TestBaselineDevicePathRefused|TestBaselineWriteRefusesIncremental|TestBaselineSpecialFileRefused|TestActionStandIn|TestPreflightPolicy|TestInstallVerifiesBeforeUse|TestScanRecordsExitCodeAndReports|TestScanPullRequest|TestScanMergeGroupBaseline|TestCommentBody|TestVerdict|TestActionRunsOnlyItsScripts|TestPRModeNeverWaitsForVerification|TestNightlyNeverPassesUnverified|TestNightlyNeverLooserThanPR|TestProjectFileCannotLoosenNightlyGate|TestUnverifiedGateNeverLoosens|TestProjectCannotLoosenTheModeGate|TestScanWorkingDirectoryScope|TestRedactPasswordShapesPentest|TestSplitImageCheckedWhole|TestDockerfileOutsideFormRefused|TestDockerfileAllowlistIsClosed|TestBuildUsesCheckedDockerfile|TestPlanBuildRefuses|TestRecipeTextNeverReachesPlanner|TestRecipeGuardCatchesBrokenPath|TestFailingFixturesRefused|TestHostileHintStaysData|TestStabilityNeverDropsCandidates|TestStabilityNeverLowersRisk|TestStabilityReplayIsDeterministic|TestStabilityChecked|TestReadJSONChecksStability|TestTamperedRecipeFailsScan|TestRecipePolicyAllowlist|TestProjectFileCannotAddRecipeSources|TestScanIgnoresRepositoryRecipes|TestParseLockRefuses|TestVerifyRefusesTampering|TestRecipeAddRefuses|TestBuildMirrorConfined|TestBuildMirrorRefused|TestBuildMirrorKeepsChecks|TestProjectCannotSetBuildMirror|TestMirrorRulesMatchConfig|TestMCPWritesOnlyUnderCreep|TestMCPStartsNoContainer|TestMCPRefusesHostileArguments|TestLinkReachCatchesNet|TestSDKUsesAllowlisted|TestLoadVerifiesEveryPin|TestCloudBenchPublishesNoEndpointOrReplies|TestRealLinkCatchesInlinedCalls|TestResumeRefusesChangedRun|TestResumeServesFinishedStepsFirst|TestInitCreateIsExclusive|TestReopenedLogChargesBudget|TestPackageReposTokenOnlyInPushStep|TestPackageReposFailsClosed|TestPackageReposCheckPins|TestPackageCheckReadOnly|TestUnfitModelRefused|TestScanRefusesUnfitModel|TestAllowUnfitModelLabelsFindings|TestTaskSetNamesNoLanguage|TestTaskSetUsesOnlyPromptBuiltins|TestBuiltinAllowlistCatchesLanguageAPIs|TestBothTwinsCallTheClassSink|TestSafeTwinsUseTheirClassMitigation|TestMitigationChecksRefuseWeakenedGuards|TestSafeTwinsCleanInEveryClass|TestV05CacheNotServed|TestCalibrationIgnoresRepositoryLanguages|TestCalibrationScopeInEveryFormat|TestSyntheticEnvNeverOnArgv|TestExitZeroNeverHidesUnreadText|TestUnreadTextFailsTheRun|TestRulesNameNoEcosystem|TestReadsAnyTextFile|TestVendorProofs|TestVendorCannotHideTheRepository|TestPlantedIndexNeverExitsZero|TestIndexMatchesTree|TestVendorBound|TestScanDirectoryLinkExitCode|TestProofsCapIgnoreRules|TestProofsCapIgnoreSegmentsAndBytes|TestProofsDeepChain|TestProofsAgreeWithGit|TestGitGlob|TestGitIgnoreParsesLikeGit|TestVendorNotProvenInEveryFormat|TestVendorNotProvenRefusesUnknownCap|TestWalkPastIgnoreCapReadsEverything|TestWalkUnreadableIgnoreFileReadsEverything|TestIgnoreFileSwapRefused|TestVendorProofsIgnoreFileBounds|TestVendorSkippedInEveryFormat|TestReadJSONRefusesForgedVendorTotals|TestPresetsLiveKeysOnlyInDoctorSteps|TestPresetsLiveDoctor|TestLockfilesPinTheCheckedVersion|TestPagesWorkflowDeploysOnlyFromMain|TestSecretsScanRange|TestSecretsJobRunsOnlyTheScanScript|TestNetPathRulesMatch|TestTestShardCoversEverything|TestTestShardFailsClosed|TestNonRaceTestJobIsRequired|TestStaticChecksRunOnce|TestMakeCheckRunsEveryShard|TestArchivesShipNotice|TestNoticeHoldsGitleaksLicense|TestArchiveFilesScript|TestReleaseDryRunChecksArchives|TestNoticesDriftFails|TestNoticesNeverDropAModule|TestNoticesRefuseLinkedLicense|TestReleaseOneApproval|TestOnlyReleaseWorkflowUsesReleaseEnvironment|TestReleaseTrainWorkflow|TestReleaseTagCreators|TestReleaseTagsNeverMove|TestTrainRefuses|TestTrainRequiresReviewedCommit|TestTrainChecksEveryReview|TestTrainResumesOnlyItsOwnMerge|TestReleaseTagScript|TestReleasePrepScript|TestReleaseVerifyScript|TestWaitJobPassesOnlyOnSuccess|TestPackageTokenPreflightJob|TestGoreleaserReleasesTheTriggeringTag|TestReleaseChecksumsFailsClosed|TestFileWorkRefusesWorstCase|TestRedactJoinedPassphraseUnderCredentialKey|TestTextKey
PROTECTION_PKGS  := ./internal/gateway ./internal/calibrate ./internal/config ./internal/redact ./internal/models ./internal/planner ./internal/reader ./internal/discover ./internal/tools/budget ./internal/cli ./internal/sandbox ./internal/verify ./internal/report ./internal/baseline ./internal/scanrun ./internal/tools/actionscripts ./internal/recipe ./internal/mcp ./internal/tools/linkcheck ./internal/recipestore ./internal/tools/benchgate ./internal/tools/releasescripts ./internal/tools/releasetrain ./internal/vendortree ./internal/repofile ./internal/tools/presetslive ./internal/tools/sitedocs ./internal/tools/ciscripts ./internal/tools/notices
FUZZTIME ?= 30s
protections:
	go test -count=1 -run '^($(PROTECTION_TESTS))$$' $(PROTECTION_PKGS)
	go test -run '^$$' -fuzz '^FuzzScanSendsNoSecret$$' -fuzztime $(FUZZTIME) ./internal/gateway

# Fails when docs/map.md differs from what make map would write.
map-check:
	go run ./internal/tools/pkgmap -check

# Reports drift, applies .github/settings, creates or updates each ruleset in
# .github/rulesets (file name = ruleset name), then checks again, so a setting
# GitHub did not take fails the run. Re-running after a reviewed change is safe.
# Needs gh authenticated as an admin.
REPO ?= Ludocius/creep
rulesets:
	@rc=0; bash .github/scripts/settings-drift.sh "$(REPO)" || rc=$$?; [ "$$rc" -le 1 ] || exit "$$rc"
	@$(MAKE) --no-print-directory repo-settings
	@for f in .github/rulesets/*.json; do \
		name="$$(basename "$$f" .json)"; \
		id="$$(gh api "repos/$(REPO)/rulesets" --jq ".[] | select(.name == \"$$name\") | .id")" || exit 1; \
		if [ -n "$$id" ]; then \
			echo "update $$name ($$id)"; gh api -X PUT "repos/$(REPO)/rulesets/$$id" --input "$$f" >/dev/null || exit 1; \
		else \
			echo "create $$name"; gh api -X POST "repos/$(REPO)/rulesets" --input "$$f" >/dev/null || exit 1; \
		fi; \
	done
	@bash .github/scripts/settings-drift.sh "$(REPO)"

# The release environment only deploys v* tags: any other deployment policy
# fails the run before Actions settings change, and the tag policy is added
# only when missing because POSTing a duplicate fails. allowed_actions must be
# selected before the allowlist is accepted. immutable-releases.json records
# the expected state for the drift check; code never turns immutable releases off.
# bench-cloud, which holds the cloud bench key (#36), deploys only the main
# branch (a custom policy: main is protected by a ruleset, not classic branch
# protection) and needs the maintainer's approval. presets-live, which holds
# the model CLI keys of the weekly preset check (#419), deploys only main too
# but has no reviewer, or every scheduled run would wait for one. github-pages,
# which the docs site deploys to (#460, ADR 0042), deploys only main, no
# reviewer, so every merge publishes the site. release-tag, which holds the
# release App key that opens the release-prep pull request and will create v*
# tags once the App is added to release-tag-creation (#775, ADR 0048), deploys only main, no reviewer: the dispatch, the merge
# and the release environment are the maintainer's three decisions.
MAIN_ONLY_ENVS := bench-cloud presets-live github-pages release-tag
repo-settings:
	@echo "update environment release"; gh api -X PUT "repos/$(REPO)/environments/release" --input .github/settings/release-environment.json >/dev/null
	@for env in $(MAIN_ONLY_ENVS); do \
		echo "update environment $$env"; gh api -X PUT "repos/$(REPO)/environments/$$env" --input ".github/settings/$$env-environment.json" >/dev/null || exit 1; \
	done
	@extra="$$(gh api --paginate "repos/$(REPO)/environments/release/deployment-branch-policies" --jq '.branch_policies[] | select(.name != "v*" or .type != "tag") | "\(.type) \(.name)"')" || exit 1; \
	if [ -n "$$extra" ]; then \
		echo "environment release has deployment policies other than the v* tag; remove them in its settings:" >&2; \
		printf '%s\n' "$$extra" | LC_ALL=C tr -c '[:graph:]\n' ' ' >&2; exit 1; \
	fi
	@n="$$(gh api "repos/$(REPO)/environments/release/deployment-branch-policies" --jq '[.branch_policies[] | select(.name == "v*" and .type == "tag")] | length')" || exit 1; \
	if [ "$$n" = 0 ]; then \
		echo "add tag policy v*"; gh api -X POST "repos/$(REPO)/environments/release/deployment-branch-policies" -f name='v*' -f type=tag >/dev/null || exit 1; \
	fi
	@for env in $(MAIN_ONLY_ENVS); do \
		extra="$$(gh api --paginate "repos/$(REPO)/environments/$$env/deployment-branch-policies" --jq '.branch_policies[] | select(.name != "main" or .type != "branch") | "\(.type) \(.name)"')" || exit 1; \
		if [ -n "$$extra" ]; then \
			echo "environment $$env has deployment policies other than the main branch; remove them in its settings:" >&2; \
			printf '%s\n' "$$extra" | LC_ALL=C tr -c '[:graph:]\n' ' ' >&2; exit 1; \
		fi; \
		n="$$(gh api "repos/$(REPO)/environments/$$env/deployment-branch-policies" --jq '[.branch_policies[] | select(.name == "main" and .type == "branch")] | length')" || exit 1; \
		if [ "$$n" = 0 ]; then \
			echo "add branch policy main to $$env"; gh api -X POST "repos/$(REPO)/environments/$$env/deployment-branch-policies" -f name=main -f type=branch >/dev/null || exit 1; \
		fi; \
	done
	@echo "update actions permissions"; gh api -X PUT "repos/$(REPO)/actions/permissions" --input .github/settings/actions-permissions.json >/dev/null
	@echo "update allowed actions"; gh api -X PUT "repos/$(REPO)/actions/permissions/selected-actions" --input .github/settings/actions-selected.json >/dev/null
	@echo "update workflow permissions"; gh api -X PUT "repos/$(REPO)/actions/permissions/workflow" --input .github/settings/workflow-permissions.json >/dev/null
	@echo "enable immutable releases"; gh api -X PUT "repos/$(REPO)/immutable-releases" >/dev/null

# Read-only: reports every difference between .github/rulesets,
# .github/settings and the live repository; exits 1 on drift, 2 when a setting
# cannot be read. Not in make check: it needs an admin gh token CI does not have.
repo-settings-check:
	@bash .github/scripts/settings-drift.sh "$(REPO)"

# Checks a hand-minted installation token of the package GitHub App (#413,
# #429). Paste it at the prompt (not echoed) or pipe it on stdin;
# it never reaches argv, the output or a file. Its two writes, a branch at the
# all-zero object and a pull request from main into main, are refused by
# GitHub (422), which proves Contents and Pull requests write; if GitHub ever
# creates either, the script deletes or closes it and fails.
package-token:
	@bash .github/scripts/package-token-preflight.sh --stdin

# The documentation site (website/, ADR 0042): exact versions from the
# committed package-lock.json, install scripts off. The build fails on a
# broken link (onBrokenLinks: 'throw').
docs:
	cd website && npm ci --ignore-scripts --no-audit --no-fund && npm run build

# Re-records the site's GIFs from website/tapes/*.tape (ADR 0042): creep and
# the stub model (internal/tools/stubmodel) built for Linux, then VHS from its
# image pinned by digest, one container per tape with no network. Nothing is
# installed on the host but the image. TAPES=website/tapes/doctor.tape
# re-records one. RELEASE_VERSION=vX.Y.Z stamps the build as the release being
# prepared (release prep, before the tag: CONTRIBUTING.md Releasing step 2);
# without it the version is git describe's. Before any tape,
# website/tapes/notice-check.sh runs that build's creep version in the image
# and stops if it prints the staleness notice (#736), so no GIF shows it.
VHS_IMAGE := ghcr.io/charmbracelet/vhs@sha256:7aeb3b71e4bb872e0177b6945a622c252ee9ced46b7a0007ede1b96c557799ca
TAPES ?= $(filter-out website/tapes/common.tape,$(wildcard website/tapes/*.tape))
gifs: export CREEP_VERSION = $(or $(RELEASE_VERSION),$(VERSION))
gifs: export CREEP_COMMIT = $(COMMIT)
gifs: export CREEP_DATE = $(DATE)
gifs:
	@v="$$(printf '%s' "$$CREEP_VERSION" | tr -cd '$(SAFE_CHARS)')"; \
	c="$$(printf '%s' "$$CREEP_COMMIT" | tr -cd '$(SAFE_CHARS)')"; \
	d="$$(printf '%s' "$$CREEP_DATE" | tr -cd '0-9')"; \
	arch="$$(docker version --format '{{.Server.Arch}}')" || exit 1; \
	set -x; \
	CGO_ENABLED=0 GOOS=linux GOARCH="$$arch" go build -trimpath -ldflags "-s -w -X $(BUILDINFO).version=$${v:-dev} -X $(BUILDINFO).commit=$${c:-unknown} -X $(BUILDINFO).date=$${d}" -o website/tapes/.bin/creep ./cmd/creep && \
	CGO_ENABLED=0 GOOS=linux GOARCH="$$arch" go build -trimpath -o website/tapes/.bin/stubmodel ./internal/tools/stubmodel
	@MSYS_NO_PATHCONV=1 sh website/tapes/notice-check.sh docker run --rm --network none -v "$(CURDIR)/website/tapes/.bin:/opt/creep:ro" \
		--entrypoint /opt/creep/creep $(VHS_IMAGE)
	@for t in $(TAPES); do \
		echo "vhs $$t"; \
		MSYS_NO_PATHCONV=1 docker run --rm --network none -v "$(CURDIR)/website:/vhs" -v "$(CURDIR)/website/tapes/.bin:/opt/creep:ro" \
			$(VHS_IMAGE) "tapes/$$(basename "$$t")" || exit 1; \
	done

clean:
	rm -f bin/creep bin/creep.exe
	rm -rf website/tapes/.bin
