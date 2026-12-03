package fieldops

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrNoEXIFData indicates the provided payload did not contain an EXIF APP1 header.
var ErrNoEXIFData = errors.New("no EXIF metadata found in image")

// EXIFData represents extracted photographic and GPS telemetry metadata from a 4K field upload.
type EXIFData struct {
	HasGPS           bool    `json:"has_gps"`
	Latitude         float64 `json:"gps_latitude,omitempty"`
	Longitude        float64 `json:"gps_longitude,omitempty"`
	AltitudeMeters   float64 `json:"gps_altitude_meters,omitempty"`
	CameraMake       string  `json:"camera_make,omitempty"`
	CameraModel      string  `json:"camera_model,omitempty"`
	DateTimeOriginal string  `json:"datetime_original,omitempty"`
	SHA256           string  `json:"sha256"`
}

// ExtractEXIFFromBase64 decodes a base64 (or data-URI) JPEG payload and extracts EXIF metadata.
func ExtractEXIFFromBase64(encoded string) (*EXIFData, error) {
	raw := strings.TrimSpace(encoded)
	if idx := strings.Index(raw, ","); idx != -1 && strings.HasPrefix(raw[:idx], "data:") {
		raw = raw[idx+1:]
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid base64 image payload: %w", err)
	}
	return ExtractEXIF(b)
}

// ExtractEXIF parses JPEG APP1 EXIF/TIFF IFDs in pure Go to recover GPS coordinates, camera model, and capture timestamp.
func ExtractEXIF(data []byte) (*EXIFData, error) {
	sum := sha256.Sum256(data)
	out := &EXIFData{
		SHA256: hex.EncodeToString(sum[:]),
	}

	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return out, ErrNoEXIFData
	}

	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		marker := data[pos+1]
		if marker == 0xDA || marker == 0xD9 { // SOS or EOI
			break
		}
		if marker == 0x00 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2
			continue
		}
		segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if segLen < 2 || pos+2+segLen > len(data) {
			break
		}
		seg := data[pos+4 : pos+2+segLen]
		if marker == 0xE1 && len(seg) > 6 && bytes.Equal(seg[:6], []byte("Exif\x00\x00")) {
			if err := parseTIFF(seg[6:], out); err != nil {
				return out, err
			}
			return out, nil
		}
		pos += 2 + segLen
	}
	return out, ErrNoEXIFData
}

func parseTIFF(tiff []byte, out *EXIFData) error {
	if len(tiff) < 8 {
		return ErrNoEXIFData
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return errors.New("invalid TIFF byte order")
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return errors.New("invalid TIFF magic")
	}
	ifd0Offset := int(bo.Uint32(tiff[4:8]))
	exifIFDOffset, gpsIFDOffset := parseIFD0(tiff, bo, ifd0Offset, out)
	if exifIFDOffset > 0 {
		parseExifIFD(tiff, bo, exifIFDOffset, out)
	}
	if gpsIFDOffset > 0 {
		parseGPSIFD(tiff, bo, gpsIFDOffset, out)
	}
	return nil
}

type ifdEntry struct {
	tag   uint16
	typ   uint16
	count uint32
	val   [4]byte
}

func readIFD(tiff []byte, bo binary.ByteOrder, offset int) []ifdEntry {
	if offset < 0 || offset+2 > len(tiff) {
		return nil
	}
	n := int(bo.Uint16(tiff[offset : offset+2]))
	entries := make([]ifdEntry, 0, n)
	cur := offset + 2
	for i := 0; i < n && cur+12 <= len(tiff); i++ {
		var e ifdEntry
		e.tag = bo.Uint16(tiff[cur : cur+2])
		e.typ = bo.Uint16(tiff[cur+2 : cur+4])
		e.count = bo.Uint32(tiff[cur+4 : cur+8])
		copy(e.val[:], tiff[cur+8:cur+12])
		entries = append(entries, e)
		cur += 12
	}
	return entries
}

func typeSize(typ uint16) int {
	switch typ {
	case 1, 2, 6, 7:
		return 1
	case 3, 8:
		return 2
	case 4, 9:
		return 4
	case 5, 10:
		return 8
	default:
		return 0
	}
}

func entryBytes(tiff []byte, bo binary.ByteOrder, e ifdEntry) []byte {
	total := int(e.count) * typeSize(e.typ)
	if total <= 0 {
		return nil
	}
	if total <= 4 {
		return e.val[:total]
	}
	off := int(bo.Uint32(e.val[:]))
	if off < 0 || off+total > len(tiff) {
		return nil
	}
	return tiff[off : off+total]
}

func entryASCII(tiff []byte, bo binary.ByteOrder, e ifdEntry) string {
	b := entryBytes(tiff, bo, e)
	return strings.TrimRight(string(b), "\x00 ")
}

func entryRationals(tiff []byte, bo binary.ByteOrder, e ifdEntry) []float64 {
	b := entryBytes(tiff, bo, e)
	if len(b) < 8 {
		return nil
	}
	out := make([]float64, 0, len(b)/8)
	for i := 0; i+8 <= len(b); i += 8 {
		num := bo.Uint32(b[i : i+4])
		den := bo.Uint32(b[i+4 : i+8])
		if den == 0 {
			out = append(out, 0)
		} else {
			out = append(out, float64(num)/float64(den))
		}
	}
	return out
}

func parseIFD0(tiff []byte, bo binary.ByteOrder, offset int, out *EXIFData) (exifOffset, gpsOffset int) {
	for _, e := range readIFD(tiff, bo, offset) {
		switch e.tag {
		case 0x010F:
			out.CameraMake = entryASCII(tiff, bo, e)
		case 0x0110:
			out.CameraModel = entryASCII(tiff, bo, e)
		case 0x8769:
			exifOffset = int(bo.Uint32(e.val[:]))
		case 0x8825:
			gpsOffset = int(bo.Uint32(e.val[:]))
		}
	}
	return exifOffset, gpsOffset
}

func parseExifIFD(tiff []byte, bo binary.ByteOrder, offset int, out *EXIFData) {
	for _, e := range readIFD(tiff, bo, offset) {
		if e.tag == 0x9003 || e.tag == 0x9004 {
			if out.DateTimeOriginal == "" {
				out.DateTimeOriginal = entryASCII(tiff, bo, e)
			}
		}
	}
}

func parseGPSIFD(tiff []byte, bo binary.ByteOrder, offset int, out *EXIFData) {
	var latRef, lonRef string
	var latVals, lonVals []float64
	var hasLat, hasLon bool

	for _, e := range readIFD(tiff, bo, offset) {
		switch e.tag {
		case 0x0001:
			latRef = strings.ToUpper(entryASCII(tiff, bo, e))
		case 0x0002:
			latVals = entryRationals(tiff, bo, e)
			hasLat = len(latVals) == 3
		case 0x0003:
			lonRef = strings.ToUpper(entryASCII(tiff, bo, e))
		case 0x0004:
			lonVals = entryRationals(tiff, bo, e)
			hasLon = len(lonVals) == 3
		case 0x0006:
			alts := entryRationals(tiff, bo, e)
			if len(alts) > 0 {
				out.AltitudeMeters = alts[0]
			}
		}
	}

	if hasLat && hasLon {
		lat := dmsToDecimal(latVals)
		if latRef == "S" {
			lat = -lat
		}
		lon := dmsToDecimal(lonVals)
		if lonRef == "W" {
			lon = -lon
		}
		out.Latitude = lat
		out.Longitude = lon
		out.HasGPS = true
	}
}

func dmsToDecimal(dms []float64) float64 {
	if len(dms) < 3 {
		return 0
	}
	return dms[0] + dms[1]/60.0 + dms[2]/3600.0
}

// MarshalJSONBytes encodes EXIFData to JSON for storage in media_evidences.exif_metadata.
func (e *EXIFData) MarshalJSONBytes() []byte {
	if e == nil {
		return nil
	}
	b, _ := json.Marshal(e)
	return b
}
