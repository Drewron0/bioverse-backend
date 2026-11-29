package fieldops

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

// buildSyntheticEXIFJPEG constructs a minimal valid JPEG with an APP1 EXIF segment
// containing Make, Model, DateTimeOriginal, GPSLatitude (-8.748169 S), GPSLongitude (115.167486 E), and GPSAltitude (-12.5m).
func buildSyntheticEXIFJPEG(order binary.ByteOrder) []byte {
	var tiff bytes.Buffer
	if order == binary.LittleEndian {
		tiff.WriteString("II")
	} else {
		tiff.WriteString("MM")
	}
	_ = binary.Write(&tiff, order, uint16(42))
	_ = binary.Write(&tiff, order, uint32(8)) // IFD0 offset

	// IFD0: 4 entries (Make, Model, ExifIFD, GPSIFD)
	// IFD0 starts at 8, size = 2 + 4*12 + 4 = 54 -> ends at 62
	makeStr := []byte("GoPro\x00")    // 6 bytes at offset 62
	modelStr := []byte("HERO12\x00")  // 7 bytes at offset 68
	exifIFDOffset := uint32(76)       // 1 entry: 2 + 12 + 4 = 18 -> ends at 94
	dateStr := []byte("2026:11:28 09:30:00\x00") // 20 bytes at offset 94 -> ends at 114
	gpsIFDOffset := uint32(114)       // 6 entries: 2 + 6*12 + 4 = 78 -> ends at 192
	latDataOffset := uint32(192)      // 3 rationals = 24 bytes -> ends at 216
	lonDataOffset := uint32(216)      // 3 rationals = 24 bytes -> ends at 240
	altDataOffset := uint32(240)      // 1 rational = 8 bytes -> ends at 248

	writeEntry := func(tag, typ uint16, count, val uint32) {
		_ = binary.Write(&tiff, order, tag)
		_ = binary.Write(&tiff, order, typ)
		_ = binary.Write(&tiff, order, count)
		_ = binary.Write(&tiff, order, val)
	}
	writeInlineASCII := func(tag uint16, s string) {
		_ = binary.Write(&tiff, order, tag)
		_ = binary.Write(&tiff, order, uint16(2))
		_ = binary.Write(&tiff, order, uint32(len(s)+1))
		var b [4]byte
		copy(b[:], s)
		tiff.Write(b[:])
	}

	// IFD0
	_ = binary.Write(&tiff, order, uint16(4))
	writeEntry(0x010F, 2, uint32(len(makeStr)), 62)
	writeEntry(0x0110, 2, uint32(len(modelStr)), 68)
	writeEntry(0x8769, 4, 1, exifIFDOffset)
	writeEntry(0x8825, 4, 1, gpsIFDOffset)
	_ = binary.Write(&tiff, order, uint32(0)) // next IFD

	tiff.Write(makeStr)  // 62..68
	tiff.Write(modelStr) // 68..75
	tiff.WriteByte(0)    // padding to 76

	// Exif Sub-IFD at 76
	_ = binary.Write(&tiff, order, uint16(1))
	writeEntry(0x9003, 2, uint32(len(dateStr)), 94)
	_ = binary.Write(&tiff, order, uint32(0))
	tiff.Write(dateStr) // 94..114

	// GPS Sub-IFD at 114
	_ = binary.Write(&tiff, order, uint16(6))
	writeInlineASCII(0x0001, "S")
	writeEntry(0x0002, 5, 3, latDataOffset)
	writeInlineASCII(0x0003, "E")
	writeEntry(0x0004, 5, 3, lonDataOffset)
	// AltitudeRef = 1 (below sea level)
	_ = binary.Write(&tiff, order, uint16(0x0005))
	_ = binary.Write(&tiff, order, uint16(1))
	_ = binary.Write(&tiff, order, uint32(1))
	tiff.Write([]byte{1, 0, 0, 0})
	writeEntry(0x0006, 5, 1, altDataOffset)
	_ = binary.Write(&tiff, order, uint32(0))

	// Lat: 8 deg, 44 min, 53.4084 sec S -> -8.748169
	writeRat := func(num, den uint32) {
		_ = binary.Write(&tiff, order, num)
		_ = binary.Write(&tiff, order, den)
	}
	writeRat(8, 1)
	writeRat(44, 1)
	writeRat(534084, 10000)

	// Lon: 115 deg, 10 min, 2.9496 sec E -> 115.167486
	writeRat(115, 1)
	writeRat(10, 1)
	writeRat(29496, 10000)

	// Alt: 12.5m below sea level -> -12.5
	writeRat(125, 10)

	// Wrap in JPEG SOI + APP1 + EOI
	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	app1Payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	_ = binary.Write(&jpeg, binary.BigEndian, uint16(len(app1Payload)+2))
	jpeg.Write(app1Payload)
	jpeg.Write([]byte{0xFF, 0xD9})
	return jpeg.Bytes()
}

func TestExtractEXIFFromBytes_LittleAndBigEndian(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order binary.ByteOrder
	}{
		{"LittleEndian", binary.LittleEndian},
		{"BigEndian", binary.BigEndian},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jpegBytes := buildSyntheticEXIFJPEG(tc.order)
			meta, err := ExtractEXIFFromBytes(jpegBytes)
			if err != nil {
				t.Fatalf("ExtractEXIFFromBytes failed: %v", err)
			}
			if meta.Make != "GoPro" || meta.Model != "HERO12" {
				t.Errorf("unexpected camera metadata: make=%q model=%q", meta.Make, meta.Model)
			}
			if meta.DateTimeOriginal != "2026:11:28 09:30:00" {
				t.Errorf("unexpected DateTimeOriginal: %q", meta.DateTimeOriginal)
			}
			if !meta.HasGPS || meta.GPSLatitude == nil || meta.GPSLongitude == nil {
				t.Fatalf("expected GPS coordinates to be extracted")
			}
			if math.Abs(*meta.GPSLatitude-(-8.748169)) > 0.0001 {
				t.Errorf("expected lat ~ -8.748169, got %f", *meta.GPSLatitude)
			}
			if math.Abs(*meta.GPSLongitude-115.167486) > 0.0001 {
				t.Errorf("expected lon ~ 115.167486, got %f", *meta.GPSLongitude)
			}
			if meta.GPSAltitude == nil || math.Abs(*meta.GPSAltitude-(-12.5)) > 0.01 {
				t.Errorf("expected alt ~ -12.5, got %v", meta.GPSAltitude)
			}
		})
	}
}

func TestExtractEXIFFromBytes_NoEXIF(t *testing.T) {
	_, err := ExtractEXIFFromBytes([]byte{0xFF, 0xD8, 0xFF, 0xD9})
	if err == nil {
		t.Fatalf("expected error for JPEG without EXIF")
	}
}
