package fieldops

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"math"
	"testing"
)

func buildTestJPEGWithEXIF() []byte {
	// Build a minimal valid Little-Endian TIFF block with IFD0 (Make, Model, GPS IFD pointer) + GPS IFD (-8.1234, 114.4321)
	var tiff bytes.Buffer
	tiff.WriteString("II")
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(42))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(8)) // IFD0 offset

	// IFD0 at offset 8: 3 entries -> 2 + 3*12 + 4 = 42 bytes => ends at 50
	ifd0Start := 8
	_ = ifd0Start
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(3))

	makeStr := []byte("Akaso\x00")
	modelStr := []byte("Brave 4K\x00")
	makeOff := uint32(50)
	modelOff := makeOff + uint32(len(makeStr))
	gpsIFDOff := modelOff + uint32(len(modelStr))

	// Entry 1: Make (0x010F), ASCII (2)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x010F))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(makeStr)))
	_ = binary.Write(&tiff, binary.LittleEndian, makeOff)

	// Entry 2: Model (0x0110), ASCII (2)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0110))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(len(modelStr)))
	_ = binary.Write(&tiff, binary.LittleEndian, modelOff)

	// Entry 3: GPSInfoIFDPointer (0x8825), LONG (4)
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x8825))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(1))
	_ = binary.Write(&tiff, binary.LittleEndian, gpsIFDOff)

	// Next IFD offset = 0
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	tiff.Write(makeStr)
	tiff.Write(modelStr)

	// GPS IFD at gpsIFDOff: 4 entries -> 2 + 4*12 + 4 = 54 bytes
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(4))
	latDataOff := gpsIFDOff + 54
	lonDataOff := latDataOff + 24 // 3 rationals * 8 bytes

	// GPSLatitudeRef (0x0001) = "S\0"
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0001))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(2))
	tiff.Write([]byte{'S', 0, 0, 0})

	// GPSLatitude (0x0002) = 8 deg 7 min 24.24 sec => -8.1234
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0002))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(5))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(3))
	_ = binary.Write(&tiff, binary.LittleEndian, latDataOff)

	// GPSLongitudeRef (0x0003) = "E\0"
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0003))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(2))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(2))
	tiff.Write([]byte{'E', 0, 0, 0})

	// GPSLongitude (0x0004) = 114 deg 25 min 55.56 sec => 114.4321
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(0x0004))
	_ = binary.Write(&tiff, binary.LittleEndian, uint16(5))
	_ = binary.Write(&tiff, binary.LittleEndian, uint32(3))
	_ = binary.Write(&tiff, binary.LittleEndian, lonDataOff)

	_ = binary.Write(&tiff, binary.LittleEndian, uint32(0))

	writeRational := func(num, den uint32) {
		_ = binary.Write(&tiff, binary.LittleEndian, num)
		_ = binary.Write(&tiff, binary.LittleEndian, den)
	}
	// Lat: 8, 7, 2424/100
	writeRational(8, 1)
	writeRational(7, 1)
	writeRational(2424, 100)
	// Lon: 114, 25, 5556/100
	writeRational(114, 1)
	writeRational(25, 1)
	writeRational(5556, 100)

	// Wrap in JPEG SOI + APP1 + EOI
	var jpeg bytes.Buffer
	jpeg.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	app1Payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	_ = binary.Write(&jpeg, binary.BigEndian, uint16(len(app1Payload)+2))
	jpeg.Write(app1Payload)
	jpeg.Write([]byte{0xFF, 0xD9})
	return jpeg.Bytes()
}

func TestExtractEXIF(t *testing.T) {
	raw := buildTestJPEGWithEXIF()
	encoded := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)

	meta, err := ExtractEXIFFromBase64(encoded)
	if err != nil {
		t.Fatalf("ExtractEXIFFromBase64 returned error: %v", err)
	}
	if !meta.HasGPS {
		t.Fatalf("expected HasGPS=true")
	}
	if math.Abs(meta.Latitude-(-8.1234)) > 0.0001 {
		t.Errorf("expected latitude ~ -8.1234, got %f", meta.Latitude)
	}
	if math.Abs(meta.Longitude-114.4321) > 0.0001 {
		t.Errorf("expected longitude ~ 114.4321, got %f", meta.Longitude)
	}
	if meta.CameraMake != "Akaso" || meta.CameraModel != "Brave 4K" {
		t.Errorf("unexpected camera metadata: %s %s", meta.CameraMake, meta.CameraModel)
	}
	if len(meta.SHA256) != 64 {
		t.Errorf("expected 64-char sha256 hex, got %q", meta.SHA256)
	}
}
