package validate_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jinzhu/copier"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/status"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
	"github.com/ayoisaiah/f2/v2/rename"
	"github.com/ayoisaiah/f2/v2/validate"
)

var autoFixArgs = []string{"-r", "", "-F"}

func validateTest(t *testing.T, cases []testutil.TestCase) {
	t.Helper()

	testutil.ProcessTestCaseChanges(t, cases)

	for i := range cases {
		tc := cases[i]

		testutil.RunTestCase(
			t,
			&tc,
			func(t *testing.T, tc *testutil.TestCase) {
				t.Helper()

				if len(tc.Args) == 0 {
					tc.Args = []string{"-r", ""}
				}

				conf := testutil.GetConfig(t, tc, ".")

				var expectedChanges file.Changes

				err := copier.Copy(&expectedChanges, &tc.Changes)
				if err != nil {
					t.Fatal(err)
				}

				for j := range tc.Changes {
					tc.Changes[j].Status = status.OK
				}

				conflictDetected := validate.Validate(
					tc.Changes,
					conf.AutoFixConflicts,
					conf.AllowOverwrites,
					conf.FixConflictsPatternRegex,
					conf.FixConflictsPattern,
				)

				if tc.ConflictDetected && !conflictDetected {
					t.Fatal("expected a conflict, but got none")
				}

				if !tc.ConflictDetected && conflictDetected {
					t.Fatal("did not expect a conflict, but got one")
				}

				if tc.ConflictDetected {
					testutil.CompareChanges(t, expectedChanges, tc.Changes)
				} else {
					testutil.CompareTargetPath(t, tc.Want, tc.Changes)
				}
			},
		)
	}
}

func TestValidate(t *testing.T) {
	testCases := []testutil.TestCase{
		{
			Name: "detect empty filename conflict",
			Changes: file.Changes{
				{
					Source:     "1984.pdf",
					Target:     "",
					TargetPath: "ebooks/",
					BaseDir:    "ebooks",
					Status:     status.EmptyFilename,
				},
			},
			ConflictDetected: true,
		},
		{
			Name: "detect overwriting newly renamed path conflict",
			Changes: file.Changes{
				{
					Source:  "index.js",
					Target:  "index.svelte",
					BaseDir: "dev",
				},
				{
					Source:  "index.ts",
					Target:  "index.svelte",
					Status:  status.OverwritingNewPath,
					BaseDir: "dev",
				},
			},
			ConflictDetected: true,
		},
		{
			Name: "report conflict when target path exists but changes AFTER the overwriting file is renamed",
			Changes: file.Changes{
				{
					Source:  "dsc-001.arw",
					Target:  "dsc-002.arw",
					Status:  status.PathExists,
					BaseDir: "testdata/images",
				},
				{
					Source:  "dsc-002.arw",
					Target:  "dsc-003.arw",
					Status:  status.SourceAlreadyRenamed,
					BaseDir: "testdata/images",
				},
			},
			ConflictDetected: true,
		},
		{
			Name: "don't report conflict if target file exists but changes BEFORE the overwriting file is renamed",
			Changes: file.Changes{
				{
					Source:  "dsc-001.arw",
					Target:  "dsc-000.arw",
					BaseDir: "testdata/images",
				},
				{
					Source:  "dsc-002.arw",
					Target:  "dsc-001.arw",
					BaseDir: "testdata/images",
				},
			},
			Want: []string{
				"testdata/images/dsc-000.arw",
				"testdata/images/dsc-001.arw",
			},
		},
		{
			Name: "auto fix empty filename conflict",
			Changes: file.Changes{
				{
					Source:  "1984.pdf",
					Target:  "",
					BaseDir: "ebooks",
					Status:  status.Unchanged,
				},
			},
			Want: []string{"ebooks/1984.pdf"},
			Args: autoFixArgs,
		},
		{
			Name: "auto fix path exists conflict",
			Changes: file.Changes{
				{
					Source:  "dsc-001.arw",
					Target:  "dsc-002.arw",
					BaseDir: "testdata/images",
				},
			},
			Want: []string{
				"testdata/images/dsc-002(1).arw",
			},
			Args: autoFixArgs,
		},
		{
			Name: "auto fix overwriting several files conflict",
			Changes: file.Changes{
				{
					Source:  "1984.pdf",
					Target:  "1.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "animal-farm.pdf",
					Target:  "1.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "fear-of-life.pdf",
					Target:  "1.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "lolita.pdf",
					Target:  "1.pdf",
					BaseDir: "ebooks/banned",
				},
				{
					Source:  "my-body-is-growing.pdf",
					Target:  "1.pdf",
					BaseDir: "ebooks/banned",
				},
			},
			Want: []string{
				"ebooks/1.pdf",
				"ebooks/1(1).pdf",
				"ebooks/1(2).pdf",
				"ebooks/banned/1.pdf",
				"ebooks/banned/1(1).pdf",
			},
			Args: autoFixArgs,
		},
		{
			Name: "auto fix overwriting files conflict with custom pattern",
			Changes: file.Changes{
				{
					Source:  "myFile.pdf",
					Target:  "myFile.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "myOwnFile.pdf",
					Target:  "myFile.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "aFile",
					Target:  "hisFile.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "theirFile.pdf",
					Target:  "hisFile.pdf",
					BaseDir: "ebooks",
				},
				{
					Source:  "myFile_01.pdf",
					Target:  "myFile_01.pdf",
					BaseDir: "ebooks",
				},
			},
			Want: []string{
				"ebooks/myFile.pdf",
				"ebooks/myFile_02.pdf",
				"ebooks/hisFile.pdf",
				"ebooks/hisFile_01.pdf",
				"ebooks/myFile_01.pdf",
			},
			Args: append(autoFixArgs, "--fix-conflicts-pattern", "_%02d"),
		},
		{
			Name: "auto fix custom pattern preserves counter position",
			Changes: file.Changes{
				{
					Source:  "a.jpg",
					Target:  "photo_1_backup.jpg",
					BaseDir: "images",
				},
				{
					Source:  "b.jpg",
					Target:  "photo_1_backup.jpg",
					BaseDir: "images",
				},
			},
			Want: []string{
				"images/photo_1_backup.jpg",
				"images/photo_2_backup.jpg",
			},
			Args: append(autoFixArgs, "--fix-conflicts-pattern", "_%d"),
		},
		{
			Name: "detect if target file is changing later",
			Changes: file.Changes{
				{
					Source: "03.txt",
					Target: "02.txt",
				},
				{
					Source: "02.txt",
					Target: "01.txt",
					Status: status.SourceAlreadyRenamed,
				},
				{
					Source: "01.txt",
					Target: "00.txt",
					Status: status.SourceAlreadyRenamed,
				},
			},
			ConflictDetected: true,
		},
		{
			Name: "auto fix existing target file changing later",
			Changes: file.Changes{
				{
					Source:  "dsc-001.arw",
					Target:  "dsc-002.arw",
					BaseDir: "testdata/images",
				},
				{
					Source:  "dsc-002.arw",
					Target:  "dsc-003.arw",
					BaseDir: "testdata/images",
				},
			},
			Want: []string{"testdata/images/dsc-003.arw", "testdata/images/dsc-002.arw"},
			Args: autoFixArgs,
		},
		{
			Name: "auto fix target file changing later",
			Changes: file.Changes{
				{
					Source: "03.txt",
					Target: "02.txt",
				},
				{
					Source: "02.txt",
					Target: "01.txt",
				},
				{
					Source: "01.txt",
					Target: "00.txt",
				},
			},
			Want: []string{"00.txt", "01.txt", "02.txt"},
			Args: autoFixArgs,
		},
	}

	validateTest(t, testCases)
}

func TestValidateCycles(t *testing.T) {
	testCases := []testutil.TestCase{
		{
			Name: "auto fix cyclic rename of existing files",
			Changes: file.Changes{
				{
					Source:  "dsc-001.arw",
					Target:  "dsc-002.arw",
					BaseDir: "testdata/images",
				},
				{
					Source:  "dsc-002.arw",
					Target:  "dsc-001.arw",
					BaseDir: "testdata/images",
				},
			},
			Want: []string{"testdata/images/dsc-002(1).arw", "testdata/images/dsc-001.arw"},
			Args: autoFixArgs,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.Name, func(t *testing.T) {
			runWithDeadline(t, func() {
				validateTest(t, []testutil.TestCase{tc})
			})
		})
	}
}

func TestValidateThreeFileCycle(t *testing.T) {
	runWithDeadline(t, func() {
		dir := t.TempDir()
		writeTestFiles(t, dir, "a.txt", "b.txt", "c.txt")
		changes := file.Changes{
			{Source: "a.txt", Target: "b.txt", BaseDir: dir, Status: status.OK},
			{Source: "b.txt", Target: "c.txt", BaseDir: dir, Status: status.OK},
			{Source: "c.txt", Target: "a.txt", BaseDir: dir, Status: status.OK},
		}
		testutil.UpdateFileChanges(changes)

		conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)
		if validate.Validate(
			changes,
			true,
			false,
			conf.FixConflictsPatternRegex,
			conf.FixConflictsPattern,
		) {
			t.Fatal("expected the three-file cycle to be resolved")
		}

		if err := rename.NewRenamer(conf).Rename(changes); err != nil {
			t.Fatal(err)
		}

		checkFileContents(t, dir, "b(1).txt", "a.txt")
		checkFileContents(t, dir, "a.txt", "c.txt")
		checkFileContents(t, dir, "c.txt", "b.txt")
	})
}

func TestValidateCycleSkipsOccupiedSuffixes(t *testing.T) {
	runWithDeadline(t, func() {
		dir := t.TempDir()
		for _, name := range []string{"a.txt", "b.txt", "c.txt", "b(2).txt"} {
			if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}

		validateTest(t, []testutil.TestCase{
			{
				Name: "skip a reserved target and an existing file",
				Changes: file.Changes{
					{Source: "a.txt", Target: "b.txt", BaseDir: dir},
					{Source: "b.txt", Target: "a.txt", BaseDir: dir},
					{Source: "c.txt", Target: "b(1).txt", BaseDir: dir},
				},
				Want: []string{
					filepath.Join(dir, "b(3).txt"),
					filepath.Join(dir, "a.txt"),
					filepath.Join(dir, "b(1).txt"),
				},
				Args: autoFixArgs,
			},
		})
	})
}

// A validator stuck retrying a conflict must not block the rest of the suite.
func runWithDeadline(t *testing.T, run func()) {
	t.Helper()

	const (
		childEnv  = "F2_VALIDATE_TEST_CHILD"
		completed = "validation subprocess completed test body"
		deadline  = 10 * time.Second
	)
	if os.Getenv(childEnv) == t.Name() {
		run()
		t.Log(completed)

		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), deadline)
	defer cancel()

	parts := strings.Split(t.Name(), "/")
	for i, part := range parts {
		parts[i] = "^" + regexp.QuoteMeta(part) + "$"
	}

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run="+strings.Join(parts, "/"), "-test.v")
	tmp := t.TempDir()
	cmd.Env = append(os.Environ(), childEnv+"="+t.Name(), "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)

	output, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("validation subprocess exceeded its %s deadline\n%s", deadline, output)
	}

	if err != nil {
		t.Fatalf("validation subprocess failed: %v\n%s", err, output)
	}

	if !strings.Contains(string(output), completed) {
		t.Fatalf("validation subprocess did not complete the test body\n%s", output)
	}
}

func validateFileCycle(
	t *testing.T,
	nameA, nameB string,
	expectUnresolved bool,
	filenameLength func(string) int,
) {
	t.Helper()

	dir := t.TempDir()
	writeTestFiles(t, dir, nameA, nameB)
	changes := file.Changes{
		{Source: nameA, Target: nameB, BaseDir: dir, Status: status.OK},
		{Source: nameB, Target: nameA, BaseDir: dir, Status: status.OK},
	}
	testutil.UpdateFileChanges(changes)

	conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)

	conflict := validate.Validate(
		changes,
		conf.AutoFixConflicts,
		conf.AllowOverwrites,
		conf.FixConflictsPatternRegex,
		conf.FixConflictsPattern,
	)
	if conflict != expectUnresolved {
		t.Fatalf("unresolved conflict = %t, want %t", conflict, expectUnresolved)
	}

	if expectUnresolved {
		if changes[0].Status != status.SourceAlreadyRenamed ||
			changes[0].TargetPath != filepath.Join(dir, nameB) ||
			changes[1].TargetPath != filepath.Join(dir, nameA) {
			t.Fatalf("expected an unresolved cycle with the original targets, got %v", changes)
		}

		return
	}

	for _, ch := range changes {
		if base := filepath.Base(ch.TargetPath); filenameLength(base) > 255 {
			t.Fatalf("invalid target %q", base)
		}

		if ch.SourcePath == ch.TargetPath || ch.Status == status.Ignored {
			t.Fatalf("rename was skipped for %q", ch.Source)
		}
	}

	if err := rename.NewRenamer(conf).Rename(changes); err != nil {
		t.Fatalf("execute rename plan: %v", err)
	}

	for _, ch := range changes {
		got, err := os.ReadFile(ch.TargetPath)
		if err != nil || string(got) != ch.Source {
			t.Fatalf(
				"target %q: got contents %q, want %q (read error: %v)",
				ch.TargetPath,
				got,
				ch.Source,
				err,
			)
		}
	}
}

func makeAcyclicChain(tb testing.TB, count int) file.Changes {
	tb.Helper()

	dir := tb.TempDir()

	changes := make(file.Changes, count)
	for i := range count {
		src := fmt.Sprintf("page-%04d.txt", i+1)
		dst := fmt.Sprintf("page-%04d.txt", i+2)

		if err := os.WriteFile(filepath.Join(dir, src), nil, 0o600); err != nil {
			tb.Fatal(err)
		}

		changes[i] = &file.Change{Source: src, Target: dst, BaseDir: dir, Status: status.OK}
	}

	testutil.UpdateFileChanges(changes)

	return changes
}

func TestValidateIdenticalPaths(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, "existing")

	for _, tc := range []struct {
		name          string
		initial, want status.Status
		conflict      bool
	}{
		{name: "existing", initial: status.OK, want: status.Unchanged},
		{name: "missing", initial: status.SourceNotFound, want: status.SourceNotFound, conflict: true},
		{name: "ignored", initial: status.Ignored, want: status.Ignored},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changes := file.Changes{
				{BaseDir: dir, Source: tc.name, Target: tc.name, Status: tc.initial},
			}
			testutil.UpdateFileChanges(changes)

			conflict := validate.Validate(changes, false, true, nil, "")

			ch := changes[0]
			if conflict != tc.conflict || ch.Status != tc.want || ch.WillOverwrite {
				t.Fatalf(
					"got conflict=%t, status=%s, overwrite=%t, want conflict=%t, status=%s, overwrite=false",
					conflict,
					ch.Status.ID,
					ch.WillOverwrite,
					tc.conflict,
					tc.want.ID,
				)
			}
		})
	}
}

func TestValidateClaimedTarget(t *testing.T) {
	// Force counter overflow so auto-fix preserves the original conflict status.
	target := "photo(" + strings.Repeat("9", 30) + ").jpg"
	for _, tc := range []struct {
		name, source string
		want         status.Status
	}{
		{name: "new destination", source: "first.jpg", want: status.OverwritingNewPath},
		{name: "unchanged owner", source: target, want: status.PathExists},
		{name: "case-only owner", source: strings.ToUpper(target), want: status.PathExists},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFiles(t, dir, tc.source, "second.jpg")

			if tc.want == status.PathExists {
				writeTestFiles(t, dir, target)
			}

			changes := file.Changes{
				{BaseDir: dir, Source: tc.source, Target: target, Status: status.OK},
				{BaseDir: dir, Source: "second.jpg", Target: target, Status: status.OK},
			}
			testutil.UpdateFileChanges(changes)

			conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)

			conflict := validate.Validate(
				changes,
				true,
				false,
				conf.FixConflictsPatternRegex,
				conf.FixConflictsPattern,
			)
			if got := changes[1].Status; !conflict || got != tc.want {
				t.Fatalf(
					"got conflict=%t, status=%s, want conflict=true, status=%s",
					conflict,
					got.ID,
					tc.want.ID,
				)
			}
		})
	}
}

func TestValidateEarlierSources(t *testing.T) {
	for _, tc := range []struct {
		want   status.Status
		name   string
		owners file.Changes
	}{
		{name: "ignored", owners: file.Changes{{Target: "new", Status: status.Ignored}}, want: status.PathExists},
		{name: "missing", owners: file.Changes{{Target: "new", Status: status.SourceNotFound}}, want: status.PathExists},
		{name: "case only", owners: file.Changes{{Target: "A", Status: status.OK}}, want: status.PathExists},
		{name: "unchanged", owners: file.Changes{{Target: "a", Status: status.OK}}, want: status.PathExists},
		{
			name: "ignored duplicate after move",
			owners: file.Changes{
				{Target: "new", Status: status.OK},
				{Target: "other", Status: status.Ignored},
			},
			want: status.OK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFiles(t, dir, "a", "b")

			for _, owner := range tc.owners {
				owner.BaseDir, owner.Source = dir, "a"
			}

			ch := &file.Change{BaseDir: dir, Source: "b", Target: "a", Status: status.OK}
			changes := tc.owners
			changes = append(changes, ch)
			testutil.UpdateFileChanges(changes)
			validate.Validate(changes, false, false, nil, "")

			if ch.Status != tc.want {
				t.Fatalf("status = %v, want %v", ch.Status, tc.want)
			}
		})
	}
}

func TestValidateLargeAcyclicChain(t *testing.T) {
	changes := makeAcyclicChain(t, 100)

	want := make([]string, len(changes))
	for i, ch := range changes {
		want[len(changes)-1-i] = ch.TargetPath
	}

	validateTest(t, []testutil.TestCase{
		{
			Name:    "auto fix large acyclic chain of existing files",
			Changes: changes,
			Want:    want,
			Args:    autoFixArgs,
		},
	})
}

func TestValidateCollidingTargets(t *testing.T) {
	runWithDeadline(t, func() {
		const count, occupied = 1000, 100

		changes := makeAcyclicChain(t, count)

		dir := changes[0].BaseDir
		for i := 1; i <= occupied; i++ {
			writeTestFiles(t, dir, fmt.Sprintf("shared(%d).txt", i))
		}

		want := make([]string, count)
		want[0] = filepath.Join(dir, "shared.txt")

		for i, ch := range changes {
			ch.AutoFixTarget("shared.txt")

			if i > 0 {
				want[i] = filepath.Join(dir, fmt.Sprintf("shared(%d).txt", occupied+i))
			}
		}

		validateTest(t, []testutil.TestCase{
			{
				Name:    "reserve unique targets after occupied suffixes",
				Changes: changes,
				Want:    want,
				Args:    autoFixArgs,
			},
		})
	})
}

func BenchmarkValidateAcyclicChain(b *testing.B) {
	benchmarkValidate(b, []int{10, 30, 100}, "")
}

func BenchmarkValidateCollidingTargets(b *testing.B) {
	benchmarkValidate(b, []int{100, 1000, 10000}, "shared.txt")
}

func benchmarkValidate(b *testing.B, sizes []int, sharedTarget string) {
	b.Helper()

	for _, count := range sizes {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			original := makeAcyclicChain(b, count)
			conf := testutil.GetConfig(b, &testutil.TestCase{Args: autoFixArgs}, ".")
			changes := make(file.Changes, count)

			for b.Loop() {
				b.StopTimer()

				for i, ch := range original {
					target := ch.Target
					if sharedTarget != "" {
						target = sharedTarget
					}

					changes[i] = &file.Change{
						Source: ch.Source, Target: target, BaseDir: ch.BaseDir, Status: status.OK,
					}
				}

				testutil.UpdateFileChanges(changes)
				b.StartTimer()

				if validate.Validate(
					changes,
					conf.AutoFixConflicts,
					conf.AllowOverwrites,
					conf.FixConflictsPatternRegex,
					conf.FixConflictsPattern,
				) {
					b.Fatal("unexpected conflict")
				}
			}
		})
	}
}

func writeTestFiles(t *testing.T, dir string, names ...string) {
	t.Helper()

	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestValidateDestinationOwners(t *testing.T) {
	cases := []struct {
		name, ownerTarget string
		ownerStatus       status.Status
	}{
		{"unchanged", "B.txt", status.OK},
		{"missing", "elsewhere.txt", status.SourceNotFound},
		{"case-only", "b.txt", status.OK},
		{"becomes unchanged", "", status.OK},
	}
	for _, tc := range cases {
		for _, overwrite := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/overwrite=%t", tc.name, overwrite), func(t *testing.T) {
				dir := t.TempDir()
				writeTestFiles(t, dir, "a.txt")

				if tc.ownerStatus != status.SourceNotFound {
					writeTestFiles(t, dir, "B.txt")
				}

				changes := file.Changes{
					{Source: "a.txt", Target: "B.txt", BaseDir: dir, Status: status.OK},
					{Source: "B.txt", Target: tc.ownerTarget, BaseDir: dir, Status: tc.ownerStatus},
				}
				testutil.UpdateFileChanges(changes)

				conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)
				conf.AllowOverwrites = overwrite
				_, caseAlias := os.Stat(filepath.Join(dir, "b.txt"))

				if validate.Validate(
					changes,
					true,
					overwrite,
					conf.FixConflictsPatternRegex,
					conf.FixConflictsPattern,
				) {
					t.Fatal("unexpected conflict")
				}

				if err := rename.NewRenamer(conf).Rename(changes); err != nil {
					t.Fatal(err)
				}

				incoming := "B.txt"
				if (!overwrite && tc.ownerStatus != status.SourceNotFound) ||
					(tc.name == "case-only" && caseAlias == nil) {
					incoming = "B(1).txt"
				}

				checkFileContents(t, dir, incoming, "a.txt")

				if tc.name == "case-only" {
					checkFileContents(t, dir, "b.txt", "B.txt")
				} else if !overwrite && tc.ownerStatus != status.SourceNotFound {
					checkFileContents(t, dir, "B.txt", "B.txt")
				}
			})
		}
	}
}

func checkFileContents(t *testing.T, dir, name, want string) {
	t.Helper()

	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(got) != want {
		t.Fatalf("%s: contents = %q, want %q (read error: %v)", name, got, want, err)
	}
}

func TestValidateLiteralConflictPattern(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, "photo[1].jpg")
	validateTest(t, []testutil.TestCase{
		{
			Name: "literal brackets around the counter",
			Changes: file.Changes{
				{Source: "original.jpg", Target: "photo[1].jpg", BaseDir: dir},
			},
			Want: []string{filepath.Join(dir, "photo[2].jpg")},
			Args: append(autoFixArgs, "--fix-conflicts-pattern", "[%d]"),
		},
	})
}

func TestValidateKeepsDirectoryAfterItsChild(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "parent"), 0o700); err != nil {
		t.Fatal(err)
	}

	writeTestFiles(t, dir, "other.txt", "parent/child.txt")
	changes := file.Changes{
		{Source: "other.txt", Target: "parent", BaseDir: dir, Status: status.OK},
		{Source: "parent/child.txt", Target: "parent/renamed.txt", BaseDir: dir, Status: status.OK},
		{Source: "parent", Target: "moved", BaseDir: dir, IsDir: true, Status: status.OK},
	}
	testutil.UpdateFileChanges(changes)

	conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)
	if !validate.Validate(
		changes,
		true,
		false,
		conf.FixConflictsPatternRegex,
		conf.FixConflictsPattern,
	) {
		t.Fatal("expected a conflict before moving a parent ahead of its child")
	}

	if changes[2].Source != "parent" || changes[2].Status != status.SourceAlreadyRenamed {
		t.Fatalf("expected the original order and a conflict on the parent, got %v", changes)
	}
}

func TestValidateLiteralPercentInConflictPattern(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, "photo_1%.jpg")
	validateTest(t, []testutil.TestCase{
		{
			Name: "preserve the percent after the counter",
			Changes: file.Changes{
				{Source: "original.jpg", Target: "photo_1%.jpg", BaseDir: dir},
			},
			Want: []string{filepath.Join(dir, "photo_2%.jpg")},
			Args: append(autoFixArgs, "--fix-conflicts-pattern", "_%d%"),
		},
	})
}

func TestValidateRejectsDuplicateSource(t *testing.T) {
	dir := t.TempDir()
	writeTestFiles(t, dir, "a.txt")
	changes := file.Changes{
		{Source: "a.txt", Target: "b.txt", BaseDir: dir, Status: status.OK},
		{Source: "a.txt", Target: "c.txt", BaseDir: dir, Status: status.OK},
	}
	testutil.UpdateFileChanges(changes)

	conf := testutil.GetConfig(t, &testutil.TestCase{Args: autoFixArgs}, dir)
	if !validate.Validate(
		changes,
		true,
		false,
		conf.FixConflictsPatternRegex,
		conf.FixConflictsPattern,
	) ||
		changes[1].Status != status.SourceAlreadyRenamed {
		t.Fatalf("expected duplicate source conflict, got %v", changes)
	}
}

func TestValidateCounterOverflow(t *testing.T) {
	dir := t.TempDir()
	target := "photo(" + strings.Repeat("9", 30) + ").jpg"
	writeTestFiles(t, dir, target)
	validateTest(t, []testutil.TestCase{
		{
			Name: "report conflict when an existing counter overflows",
			Changes: file.Changes{
				{Source: "original.jpg", Target: target, BaseDir: dir, Status: status.PathExists},
			},
			ConflictDetected: true,
			Args:             autoFixArgs,
		},
	})
}

func TestValidateRegexWithoutCounter(t *testing.T) {
	for _, pattern := range []string{`backup`, `_(\d+)|backup`} {
		t.Run(pattern, func(t *testing.T) {
			dir := t.TempDir()
			writeTestFiles(t, dir, "backup.txt")
			changes := file.Changes{
				{Source: "original.txt", Target: "backup.txt", BaseDir: dir, Status: status.OK},
			}
			testutil.UpdateFileChanges(changes)

			if validate.Validate(changes, true, false, regexp.MustCompile(pattern), "(%d)") {
				t.Fatal("expected the conflict to be resolved without an existing counter")
			}

			testutil.CompareTargetPath(t, []string{filepath.Join(dir, "backup(1).txt")}, changes)
		})
	}
}
