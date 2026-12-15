package replace_test

import (
	"testing"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
)

func TestIndexing(t *testing.T) {
	testCases := []testutil.TestCase{
		{
			Name: "replace with auto incrementing integers",
			Changes: file.Changes{
				{
					Source: "a.txt",
				},
				{
					Source: "b.txt",
				},
				{
					Source: "c.txt",
				},
			},
			Want: []string{"1.txt", "2.txt", "3.txt"},
			Args: []string{"-f", "a|b|c", "-r", "{%d}"},
		},
		{
			Name: "replace with multiple incrementing integers",
			Changes: file.Changes{
				{
					Source: "a.txt",
				},
				{
					Source: "b.txt",
				},
				{
					Source: "c.txt",
				},
			},
			Want: []string{"1_10_0100.txt", "2_20_0200.txt", "3_30_0300.txt"},
			Args: []string{"-f", "a|b|c", "-r", "{%d}_{10%02d10}_{100%04d100}"},
		},
		{
			Name: "replace with non-arabic numerals",
			Changes: file.Changes{
				{
					Source: "a.txt",
				},
				{
					Source: "b.txt",
				},
				{
					Source: "c.txt",
				},
			},
			Want: []string{"I_1 1_1.txt", "II_2 2_10.txt", "III_3 3_11.txt"},
			Args: []string{"-f", "a|b|c", "-r", "{%dr}_{%do} {%dh}_{%db}"},
		},
		{
			Name: "skip some numbers when incrementing",
			Changes: file.Changes{
				{
					Source: "a.txt",
				},
				{
					Source: "b.txt",
				},
				{
					Source: "c.txt",
				},
			},
			Want: []string{"16.txt", "17.txt", "18.txt"},
			Args: []string{"-f", "a|b|c", "-r", "{10%d<10-15>}"},
		},
		{
			Name: "use integer capture variables",
			Changes: file.Changes{
				{
					Source: "doc1.txt",
				},
				{
					Source: "doc4.txt",
				},
				{
					Source: "doc99.txt",
				},
			},
			Want: []string{"001.txt", "004.txt", "099.txt"},
			Args: []string{"-f", "doc(\\d+)", "-r", "{$1%03d}"},
		},
		{
			Name: "combine capture variable indices with regular indices",
			Changes: file.Changes{
				{
					Source: "1 doc 2 4000.txt",
				},
				{
					Source: "60 80 90.txt",
				},
				{
					Source: "doc100 doc150.txt",
				},
			},
			Want: []string{
				"001_0005 doc 002_0005 4000_0005.txt",
				"060_0006 080_0006 090_0006.txt",
				"doc100_0007 doc150_0007.txt",
			},
			Args: []string{"-f", "(\\d+)", "-r", "{$1%03d}_{5%04d}"},
		},
		{
			Name: "use multiple integer capture variables",
			Changes: file.Changes{
				{
					Source: "1 doc 2 4000.txt",
				},
				{
					Source: "60 80 90.txt",
				},
				{
					Source: "doc100 doc150.txt",
				},
			},
			Want: []string{
				"001 doc 002 4000.txt",
				"060 080 090.txt",
				"doc100 doc150.txt",
			},
			Args: []string{"-f", "(\\d+)", "-r", "{$1%03d}"},
		},
		{
			Name: "skip numbers independently with two capture variables",
			Changes: file.Changes{
				{Source: "1-5.txt"},
				{Source: "1-6.txt"},
			},
			Want: []string{"2_5.txt", "2_6.txt"},
			Args: []string{"-f", `(\d+)-(\d+)`, "-r", "{$1%d<1>}_{$2%d}"},
		},
		{
			Name: "skip numbers next to an integer capture variable",
			Changes: file.Changes{
				{
					Source: "1.txt",
				},
				{
					Source: "2 3.txt",
				},
				{
					Source: "4.txt",
				},
			},
			Want: []string{
				"01_1.txt",
				"02_3 03_3.txt",
				"04_4.txt",
			},
			Args: []string{"-f", "(\\d+)", "-r", "{$1%02d}_{%d<2>}"},
		},
		{
			Name: "reset skipped plain indices per directory alongside a capture",
			Changes: file.Changes{
				{BaseDir: "a", Source: "1.txt"},
				{BaseDir: "a", Source: "2.txt"},
				{BaseDir: "a", Source: "3.txt"},
				{BaseDir: "b", Source: "4.txt"},
				{BaseDir: "b", Source: "5.txt"},
			},
			Want: []string{"a/1_1.txt", "a/2_3.txt", "a/3_4.txt", "b/4_1.txt", "b/5_3.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d}_{%d<2>}", "--reset-index-per-dir"},
		},
		{
			Name: "keep independent skip ranges for two plain indices alongside a capture",
			Changes: file.Changes{
				{Source: "5.txt"},
				{Source: "6.txt"},
				{Source: "7.txt"},
				{Source: "8.txt"},
			},
			Want: []string{"5_1_1.txt", "6_4_2.txt", "7_5_6.txt", "8_6_7.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d}_{%d<2-3>}_{%d<3-5>}"},
		},
		{
			Name: "only carry plain index skips when both indices skip numbers",
			Changes: file.Changes{
				{Source: "a5.txt"},
				{Source: "b5.txt"},
				{Source: "c5.txt"},
			},
			Want: []string{"a7_1.txt", "b7_3.txt", "c7_4.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d<5-6>}_{%d<2>}"},
		},
		{
			Name: "carry skips across a non-matching file",
			Changes: file.Changes{
				{Source: "1.txt"},
				{Source: "2.txt"},
				{Source: "other.txt"},
				{Source: "4.txt"},
			},
			Want: []string{"1_1.txt", "2_3.txt", "other.txt", "4_5.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d}_{%d<2>}"},
		},
		{
			Name: "carry skips across a non-matching file containing another index",
			Changes: file.Changes{
				{Source: "1.txt"},
				{Source: "2.txt"},
				{Source: "other{%d}.txt"},
				{Source: "4.txt"},
			},
			Want: []string{"1_1.txt", "2_3.txt", "other3.txt", "4_5.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d}_{%d<2>}"},
		},
		{
			Name: "carry skips across a closing brace adjacent to a plain index",
			Changes: file.Changes{
				{Source: "1.txt"},
				{Source: "2.txt"},
				{Source: "3}.txt"},
				{Source: "4.txt"},
			},
			Want: []string{"1_1.txt", "2_3.txt", "3_4.txt", "4_5.txt"},
			Args: []string{"-f", `(\d+)`, "-r", "{$1%d}_{%d<2>}"},
		},
		{
			Name: "use integer capture variables with explicit step",
			Changes: file.Changes{
				{
					Source: "doc1.txt",
				},
				{
					Source: "doc4.txt",
				},
				{
					Source: "doc99.txt",
				},
			},
			Want: []string{"006.txt", "009.txt", "104.txt"},
			Args: []string{"-f", "doc(\\d+)", "-r", "{$1%03d5}"},
		},
		{
			Name: "skip some numbers while indexing with capture variables",
			Changes: file.Changes{
				{
					Source: "doc1.txt",
				},
				{
					Source: "doc4.txt",
				},
				{
					Source: "doc99.txt",
				},
			},
			Want: []string{"002.txt", "005.txt", "099.txt"},
			Args: []string{"-f", "doc(\\d+)", "-r", "{$1%03d<1;4>}"},
		},
		{
			Name: "reset index per directory",
			Changes: file.Changes{
				{
					BaseDir: "folder1",
					Source:  "f1.log",
				},
				{
					BaseDir: "folder1",
					Source:  "f2.log",
				},
				{
					BaseDir: "folder2",
					Source:  "f3.log",
				},
				{
					BaseDir: "folder2",
					Source:  "f4.log",
				},
				{
					BaseDir: "folder3",
					Source:  "f5.log",
				},
				{
					BaseDir: "folder3",
					Source:  "f6.log",
				},
			},
			Want: []string{
				"folder1/f1_001.log",
				"folder1/f2_002.log",
				"folder2/f3_001.log",
				"folder2/f4_002.log",
				"folder3/f5_001.log",
				"folder3/f6_002.log",
			},
			Args: []string{
				"-f",
				".*",
				"-r",
				"{f}_{%03d}{ext}",
				"--reset-index-per-dir",
			},
		},
		{
			Name: "reset index per directory when skipping numbers",
			Changes: file.Changes{
				{
					BaseDir: "folder1",
					Source:  "f1.log",
				},
				{
					BaseDir: "folder1",
					Source:  "f2.log",
				},
				{
					BaseDir: "folder2",
					Source:  "f3.log",
				},
				{
					BaseDir: "folder2",
					Source:  "f4.log",
				},
			},
			Want: []string{
				"folder1/f1_1.log",
				"folder1/f2_3.log",
				"folder2/f3_1.log",
				"folder2/f4_3.log",
			},
			Args: []string{
				"-f",
				".*",
				"-r",
				"{f}_{%d<2>}{ext}",
				"--reset-index-per-dir",
			},
		},
	}

	replaceTest(t, testCases)
}
