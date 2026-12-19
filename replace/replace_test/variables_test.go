package replace_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ayoisaiah/f2/v2/internal/file"
	"github.com/ayoisaiah/f2/v2/internal/testutil"
)

// func getCurrentDate() string {
// 	now := time.Now()
//
// 	year, month, day := now.Date()
//
// 	return fmt.Sprintf("%d-%02d-%02d", year, month, day)
// }

func createDateFile(t *testing.T, _ string) func() {
	t.Helper()

	dateFilePath := filepath.Join("testdata", "date.txt")

	_, err := os.Create(dateFilePath)
	if err != nil {
		t.Fatal(err)
	}

	// Update file access and modification times for testdata/date.txt
	// so its always consistent
	atime := time.Date(
		2009,
		time.November,
		10,
		23,
		0,
		0,
		0,
		time.UTC,
	)
	mtime := time.Date(2019, time.January, 5, 12, 0, 0, 0, time.UTC)

	err = os.Chtimes(dateFilePath, atime, mtime)
	if err != nil {
		t.Fatal(err)
	}

	return func() {
		err = os.Remove(dateFilePath)
		if err != nil {
			t.Log(err)
		}
	}
}

func TestVariables(t *testing.T) {
	testCases := []testutil.TestCase{
		{
			Name: "replace filename and path variables",
			Changes: file.Changes{
				{
					BaseDir: "dir3/dir2/dir1",
					Source:  "file.txt",
				},
			},
			Want: []string{
				"dir3/dir2/dir1/dir1_dir3_dir2_file.txt",
			},
			Args: []string{"-f", ".*", "-r", "{p}_{3p}_{2p}_{f}{ext}"},
		},
		{
			Name: "transform string cases",
			Changes: file.Changes{
				{
					Source: "Ulysses by James Joyce.epub",
				},
			},
			Want: []string{"Ulysses - JAMES JOYCE.Epub"},
			Args: []string{
				"-f",
				"(.*) by (.*)\\.epub",
				"-r",
				"$1 - {<$2>.up}{ext.ti}",
			},
		},
		{
			Name: "normalize unicode NFKC",
			Changes: file.Changes{
				{
					Source: "𝐇𝐞𝐥𝐥𝐨 Ｗｏｒｌｄ Ⓗⓘ ᵂᵒʳˡᵈ 𝟙𝟚𝟛 ℍ𝕚 ℕ𝕦𝕞𝕓𝕖𝕣𝕤 １２３ ①②③ ⒈⒉⒊",
				},
			},
			Want: []string{
				"Hello World Hi World 123 Hi Numbers 123 123 1.2.3.",
			},
			Args: []string{"-f", ".*", "-r", "{.norm}"},
		},
		{
			Name: "remove diacritics",
			Changes: file.Changes{
				{
					Source: "Café-Übersicht_Été2024.docx",
				},
			},
			Want: []string{"Cafe-Ubersicht_Ete2024.docx"},
			Args: []string{"-f", ".*", "-r", "{.di}"},
		},
		{
			Name: "replace diacritics with non-diacritic equivalents",
			Changes: file.Changes{
				{
					Source: "ÀÁÂÃÄÅĀĂĄǍÆÇĆĈĊČĎĐÈÉÊËĒĔĖĘĚÌÍÎÏĨĪĮİĴĶĹĻĽĿŁÑŃŅŇÒÓÔÕÖØŌŐŒŔŖŘŚŜŞŠŢŤŦÙÚÛÜŨŪŬŮŰŲŴÝŶŸŹŻŽàáâãäåāăąǎæçćĉċčďđèéêëēĕėęěìíîïĩīįıĵķĺļľŀłñńņňòóôõöøōőœŕŗřśŝşšţťŧùúûüũūŭůűųŵýÿŷźżž.docx",
				},
			},
			Want: []string{
				"AAAAAAAAAAAECCCCCDDEEEEEEEEEIIIIIIIIJKLLLLLNNNNOOOOOOOOOERRRSSSSTTTUUUUUUUUUUWYYYZZZaaaaaaaaaaaecccccddeeeeeeeeeiiiiiiiijklllllnnnnoooooooooerrrsssstttuuuuuuuuuuwyyyzzz.docx",
			},
			Args: []string{"-f", ".*", "-r", "{.di}"},
		},
		{
			Name: "remove only some diacritics",
			Changes: file.Changes{
				{
					Source: "Café-Übersicht_Été2024.docx",
				},
			},
			Want: []string{"Cafe-Übersicht-Été2024.docx"},
			Args: []string{
				"-f",
				"(.*)-(.*)_(.*).docx",
				"-r",
				"{<$1>.di}-$2-$3{ext}",
			},
		},
		{
			Name: "parse arbitrary text as date",
			Changes: file.Changes{
				{
					Source: "Screenshot from 2022-04-12 14:37:35.png",
				},
				{
					Source: "Screenshot from 2022-09-26 21:19:15.png",
				},
			},
			Want: []string{
				"2022/April/Screenshot from 2022-04-12 14:37:35.png",
				"2022/September/Screenshot from 2022-09-26 21:19:15.png",
			},
			Args: []string{
				"-f",
				"Screenshot from (.*)\\.png",
				"-r",
				"{<$1>.dt.YYYY}/{<$1>.dt.MMMM}/{f}{ext}",
			},
		},
		{
			Name: "replace with Exif variables",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
				{
					BaseDir: "testdata",
					Source:  "image.dng",
				},
			},
			Want: []string{
				"testdata/2001_FUJIFILM_FinePix2400Zoom_ISO100_w100_h80_100x80_s_6mm(mm)_f3.5.jpg",
				"testdata/2005_Canon_Canon EOS 350D DIGITAL_ISO400_w8_h8_8x8_1_15s_55mm(mm)_f8.dng",
			},
			Args: []string{
				"-f", ".*", "-r", "{x.cdt.YYYY}_{exif.make}_{exif.model}_ISO{exif.iso}_w{exif.w}_h{exif.h}_{exif.wh}_{exif.et}s_{exif.fl}mm({exif.fl35}mm)_f{x.fnum}{ext}",
			},
		},
		{
			Name: "skip EXIF read errors for unmatched replacements in a chain",
			Changes: file.Changes{
				{BaseDir: "testdata", Source: "pic.jpg"},
				{BaseDir: "testdata", Source: "missing.jpg"},
			},
			Args: []string{"-f", ".jpg$", "-r", "", "-f", "^pic$", "-r", "{x.make}_{x.make}"},
			Want: []string{"testdata/FUJIFILM_FUJIFILM", "testdata/missing"},
		},
		{
			Name: "report open errors when EXIF is required",
			Changes: file.Changes{
				{BaseDir: "testdata", Source: "pic.jpg"},
				{BaseDir: "testdata", Source: "missing.jpg"},
			},
			Args:  []string{"-r", "{x.make}"},
			Error: os.ErrNotExist,
		},
		{
			Name: "preserve file order and date formats across EXIF replacements",
			Changes: file.Changes{
				{BaseDir: "testdata", Source: "image.dng"},
				{BaseDir: "testdata", Source: "pic.jpg"},
				{BaseDir: "testdata", Source: "gps.jpg"},
			},
			Want: []string{
				"testdata/01_Canon_2005-08_400",
				"testdata/02_FUJIFILM_2001-05_100",
				"testdata/03_NIKON_2008-10_64",
			},
			Args: []string{
				"-f", ".*", "-r", "{%02d}_{x.make}_{x.cdt.YYYY}",
				"-f", "$", "-r", "-{x.cdt.MM}_{x.iso}",
			},
		},
		{
			Name: "replace EXIF coordinates, software and camera settings",
			Changes: file.Changes{
				{BaseDir: "testdata", Source: "gps.jpg"},
			},
			Want: []string{
				"testdata/43.46745_11.88513_Nikon Transfer 1.1 W_112mm_1_75s.jpg",
			},
			Args: []string{"-r", "{x.lat}_{x.lon}_{x.soft}_{x.fl35}mm_{x.et}s{ext}"},
		},
		{
			Name: "replace with Exif DateTimeOriginal in Unix time",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
				{
					BaseDir: "testdata",
					Source:  "image.dng",
				},
			},
			Want: []string{
				"testdata/990297401.jpg",
				"testdata/1123095558.dng",
			},
			Args: []string{"-f", ".*", "-r", "{x.cdt.unix}{ext}"},
		},
		{
			Name: "replace with Exif DateTimeOriginal",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
				{
					BaseDir: "testdata",
					Source:  "image.dng",
				},
			},
			Want: []string{
				"testdata/2001-05-19T18:36:41Z.jpg",
				"testdata/2005-08-03T18:59:18Z.dng",
			},
			Args: []string{"-f", ".*", "-r", "{x.cdt}{ext}"},
		},
		{
			Name: "ensure slashes in ID3 variables are replaced with underscores",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "19. D_1993 F2.flac",
				},
			},
			Want: []string{
				"testdata/01. D_1993 F2_C:_Program Files_Love_The _root of All Evil.flac",
			},
			Args: []string{
				"-f", ".*", "-r", "{%02d}. {id3.title}_{id3.artist}_{id3.album}{ext}",
			},
		},
		{
			Name: "replace with ID3 variables",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "audio.flac",
				},
				{
					BaseDir: "testdata",
					Source:  "audio.mp3",
				},
				{
					BaseDir: "testdata",
					Source:  "image.dng",
				},
			},
			Want: []string{
				"testdata/TEST TITLE_Test Artist_VORBIS_FLAC_Test Album_Test AlbumArtist_3_6_2__2000_Jazz_Test Composer.flac",
				"testdata/EXIFTOOL TEST_Phil Harvey_ID3v2.2_MP3_Phil's Greatest Hits__1_5_1_2_2005_Testing_A Composer.mp3",
				"testdata/____________.dng",
			},
			Args: []string{
				"-f", ".*", "-r", "{id3.title.up}_{id3.artist}_{id3.format}_{id3.type}_{id3.album}_{id3.album_artist}_{id3.track}_{id3.total_tracks}_{id3.disc}_{id3.total_discs}_{id3.year}_{id3.genre}_{id3.composer}{ext}",
			},
		},
		{
			Name: "replace with file hash variables",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "audio.flac",
				},
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
			},
			Want: []string{
				"testdata/8A37426A720E41D527AEC7E41F483AF7_cdaf50625ba86f59260e7b5b21d1d1446979164a_fbdaadaf82b4c53e434134e2950b185456ab49cf41d64d19b941d139d58daa5a_21aa23e5b70a8f3a3f3264b5539f54b9c60309416f5049f35487da6bc3c4c6b7d4f4f94b91a206950db957886b8377ca7136faaf316b72535dae2c3b32d7bb58",
				"testdata/B760E71C50E07776346524564B263DA1_fcc230bca4f314e486c52dfb658616d3df2413e3_9161967ed308f014d8c8b6c316e844d99dd01a7e0dc9bad3124491bf675e2100_1f02b3427d0e950f45563581c030b376809546a7a5efa9b4b8ec4b5d15e221a3952cac712f8f783f68bd3d6c7032a4ad10abbaddf3596f421cca2bf0f575e67a",
			},
			Args: []string{
				"-f", ".*", "-r", "{hash.md5.up}_{hash.sha1}_{hash.sha256}_{hash.sha512}",
			},
		},
		{
			Name: "replace with file hash variables (xxHash)",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "audio.flac",
				},
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
			},
			Want: []string{
				"testdata/ddce01f1_a17d9c18766db149",
				"testdata/437a7063_64e74ba441bb49b7",
			},
			Args: []string{
				"-f", ".*", "-r", "{hash.xxh32}_{hash.xxh64}",
			},
		},
		{
			Name: "replace with file hash variables (xxHash, upper case)",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "audio.flac",
				},
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
			},
			Want: []string{
				"testdata/DDCE01F1_A17D9C18766DB149",
				"testdata/437A7063_64E74BA441BB49B7",
			},
			Args: []string{
				"-f", ".*", "-r", "{hash.xxh32.up}_{hash.xxh64.up}",
			},
		},
		{
			Name: "replace with Exiftool variables",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "image.dng",
				},
				{
					BaseDir: "testdata",
					Source:  "pic.jpg",
				},
			},
			Want: []string{
				"testdata/Canon_CANON EOS 350D DIGITAL image_x-adobe-dng.dng",
				"testdata/Canon_CANON POWERSHOT A5 image_jpeg.jpg",
			},
			Args: []string{
				"-f", ".*", "-r", "{xt.Make}_{{xt.Model.up}} {xt.MIMEType}{ext}",
			},
		},
		{
			Name: "use file access and modification times",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "date.txt",
				},
			},
			Want: []string{
				"testdata/Nov-05-2019_1546689600.txt",
			}, // date is set in TestMain
			Args: []string{
				"-f",
				".*",
				"-r",
				"{atime.MMM}-{mtime.DD}-{mtime.YYYY}_{mtime.unix}{ext}",
			},
			SetupFunc: createDateFile,
		},
		// FIXME: Seem to be flaky
		// {
		// 	Name: "use file birth and change times",
		// 	Changes: file.Changes{
		// 		{
		// 			BaseDir: "testdata",
		// 			Source:  "date.txt",
		// 		},
		// 	},
		// 	Want: []string{
		// 		fmt.Sprintf("testdata/%s.txt", getCurrentDate()),
		// 	},
		// 	SetupFunc: createDateFile,
		// 	Args: []string{
		// 		"-f",
		// 		".*",
		// 		"-r",
		// 		"{now.YYYY}-{ctime.MM}-{btime.DD}{ext}",
		// 	},
		// },
		{
			Name: "replace GPSPosition Exiftool tag using default settings",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				`testdata/43 deg 28' 2.81" N, 11 deg 53' 6.46" E.jpg`,
			},
			Args: []string{
				"-r", "{xt.GPSPosition}{ext}",
			},
		},
		{
			Name: "use --coordFormat Exiftool option to customize GPS format",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/+43.467448, +11.885127.jpg",
			},
			Args: []string{
				"-r", "{xt.GPSPosition}{ext}", "--exiftool-opts", `--coordFormat %+f`,
			},
		},
		{
			Name: "use Exiftool GPSDateTime tag default format",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/2008:10:23 14:27:07.24Z.jpg",
			},
			Args: []string{
				"-r", "{xt.GPSDateTime}{ext}",
			},
		},
		{
			Name: "use --dateFormat Exiftool option to customize date format",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/2008-10-23.jpg",
			},
			Args: []string{
				"-r", "{xt.GPSDateTime}{ext}", "--exiftool-opts", `--dateFormat %Y-%m-%d`,
			},
		},
		{
			Name: "use --dt flag to reduce repetition",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/2008-10-23.jpg",
			},
			Args: []string{
				"-r", "{YYYY}-{MM}-{DD}{ext}", "--dt", "xt.GPSDateTime",
			},
		},
		{
			Name: "If --dt is unset date token variables do not work",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/{YYYY}-{MM}-{DD}.jpg",
			},
			Args: []string{
				"-r", "{YYYY}-{MM}-{DD}{ext}",
			},
		},
		{
			Name: "using DateTimeOriginal without dt conforms to --dateFormat and ignores timezone shift",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/20081022_162839.jpg",
			},
			Args: []string{
				"-r", "{xt.DateTimeOriginal}{ext}", "--timezone", "America/New_York", "--exiftool-opts", `--dateFormat %Y%m%d_%H%M%S`,
			},
		},
		{
			Name: "use --timezone to shift timezone for formatting",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/2008-10-22T17:28:39+01:00.jpg",
			},
			Args: []string{
				"-r", "{xt.DateTimeOriginal.dt}{ext}", "--timezone", "Africa/Lagos",
			},
		},
		{
			Name: "use --api Exiftool option to customize date format",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "gps.jpg",
				},
			},
			Want: []string{
				"testdata/2008-10-23.jpg",
			},
			Args: []string{
				"-r", "{xt.GPSDateTime}{ext}", "--exiftool-opts", `--api DateFormat=%Y-%m-%d`,
			},
		},
		{
			Name: "fail to find OtherSerialNumber tag without --extractEmbedded Exiftool option",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "embedded.mp4",
				},
			},
			Want: []string{
				"testdata/.mp4",
			},
			Args: []string{
				"-r", "{xt.OtherSerialNumber}{ext}",
			},
		},
		{
			Name: "find OtherSerialNumber tag with --extractEmbedded Exiftool option",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "embedded.mp4",
				},
			},
			Want: []string{
				"testdata/HERO4 Silver.mp4",
			},
			Args: []string{
				"-r", "{xt.OtherSerialNumber}{ext}", "--exiftool-opts", `--extractEmbedded`,
			},
		},
		{
			Name: "replace file with double extension",
			Changes: file.Changes{
				{
					BaseDir: "testdata",
					Source:  "file.tar.gz",
				},
				{
					BaseDir: "testdata",
					Source:  "audio.mp3",
				},
			},
			Want: []string{
				"testdata/june.tar.gz",
				"testdata/june.mp3",
			},
			Args: []string{
				"-r", "june{2ext}",
			},
		},
	}

	replaceTest(t, testCases)
}
