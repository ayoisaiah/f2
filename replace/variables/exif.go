package variables

import (
	"bytes"
	"context"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rwcarlsen/goexif/exif"
	"github.com/rwcarlsen/goexif/tiff"

	"github.com/ayoisaiah/f2/v2/internal/config"
	"github.com/ayoisaiah/f2/v2/internal/file"
)

// Replace replaces the exif variables in an input string
// if an error occurs while attempting to get the value represented
// by the variables, it is replaced with an empty string.
func (ev exifVars) Replace(
	_ context.Context,
	conf *config.Config,
	change *file.Change,
) error {
	if len(ev.matches) == 0 {
		return nil
	}

	var x *exif.Exif

	for i := range ev.matches {
		current := &ev.matches[i]

		value, ok := change.ExifData[current.val[0]]
		if !ok && x == nil {
			if !current.regex.MatchString(change.Target) {
				continue
			}

			var err error

			x, err = getExifData(change.SourcePath)
			if err != nil {
				return err
			}
		}

		if !ok {
			value = exifValue(x, current)
		}

		tag := transformString(conf, replaceSlashes(value), current.transformToken)
		change.Target = RegexReplace(current.regex, change.Target, tag, 0, nil)
	}

	return nil
}

// PreExtractExif decodes a file once for the entire replacement chain.
// Keep only the requested values so the decoded image metadata can be released.
func PreExtractExif(change *file.Change, vars []Variables) {
	x, err := getExifData(change.SourcePath)
	if err != nil {
		// A later replacement may not match. Retry and report the error on demand.
		change.ExifData = nil
		return
	}

	change.ExifData = make(map[string]string)

	for i := range vars {
		for j := range vars[i].exif.matches {
			match := &vars[i].exif.matches[j]

			key := match.val[0]
			if _, ok := change.ExifData[key]; !ok {
				change.ExifData[key] = exifValue(x, match)
			}
		}
	}
}

// A file without decodable EXIF still needs its placeholders replaced.
func getExifData(sourcePath string) (*exif.Exif, error) {
	f, err := os.Open(sourcePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	x, err := exif.Decode(f)
	if err != nil {
		return &exif.Exif{}, nil
	}

	return x, nil
}

func exifInteger(x *exif.Exif, names ...exif.FieldName) string {
	for _, name := range names {
		tag, err := x.Get(name)
		if err != nil || tag.Count == 0 {
			continue
		}

		if n, err := tag.Int64(0); err == nil {
			return strconv.FormatInt(n, 10)
		}
	}

	return ""
}

func exifFraction(x *exif.Exif, name exif.FieldName) string {
	tag, err := x.Get(name)
	if err != nil || tag.Count == 0 {
		return ""
	}

	n, d, err := tag.Rat2(0)
	if err != nil || d == 0 {
		return ""
	}

	if name == exif.ExposureTime {
		return big.NewRat(n, d).RatString()
	}

	return strconv.FormatFloat(float64(n)/float64(d), 'f', -1, 64)
}

func exifString(x *exif.Exif, name exif.FieldName) string {
	tag, err := x.Get(name)
	if err != nil || (tag.Format() != tiff.StringVal && tag.Format() != tiff.UndefVal) {
		return ""
	}

	return exifText(tag.Val)
}

// Skip leading NUL padding before looking for the string terminator.
func exifText(raw []byte) string {
	raw, _, _ = bytes.Cut(bytes.TrimLeft(raw, "\x00"), []byte{0})
	if !utf8.Valid(raw) {
		return ""
	}

	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return -1
	}, string(raw))
}

func getExifDate(dateTimeString, token string) string {
	dateTimeSlice := strings.Split(dateTimeString, " ")

	// must include date and time components
	expectedLength := 2
	if len(dateTimeSlice) < expectedLength {
		return ""
	}

	dateString := strings.ReplaceAll(dateTimeSlice[0], ":", "-")
	timeString := dateTimeSlice[1]

	dateTime, err := time.Parse(time.RFC3339, dateString+"T"+timeString+"Z")
	if err != nil {
		return ""
	}

	return replaceDateToken(dateTime, token)
}

func exifValue(x *exif.Exif, current *exifVarMatch) string {
	switch current.attr {
	case "cdt":
		return getExifDate(exifString(x, exif.DateTimeOriginal), current.timeStr)
	case "soft":
		return exifString(x, exif.Software)
	case "model":
		return exifString(x, exif.Model)
	case "lens":
		return exifString(x, exif.LensModel)
	case "make":
		return exifString(x, exif.Make)
	case "iso":
		return exifInteger(x, exif.ISOSpeedRatings)
	case "et":
		return exifFraction(x, exif.ExposureTime)
	case "fnum":
		return exifFraction(x, exif.FNumber)
	case "fl":
		return exifFraction(x, exif.FocalLength)
	case "fl35":
		return exifInteger(x, exif.FocalLengthIn35mmFilm)
	case "lat", "lon":
		lat, lon, err := x.LatLong()
		if err != nil {
			return ""
		}

		if current.attr == "lat" {
			return fmt.Sprintf("%.5f", lat)
		}

		return fmt.Sprintf("%.5f", lon)
	case "w":
		return exifInteger(x, exif.ImageWidth, exif.PixelXDimension)
	case "h":
		return exifInteger(x, exif.ImageLength, exif.PixelYDimension)
	case "wh":
		return exifInteger(x, exif.ImageWidth, exif.PixelXDimension) + "x" +
			exifInteger(x, exif.ImageLength, exif.PixelYDimension)
	}

	return ""
}
