package fieldops

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// EXIFMetadata represents parsed camera and GPS metadata extracted from a JPEG/TIFF image.
type EXIFMetadata struct {
	Make             string   `json:"make,omitempty"`
	Model            string   `json:"model,omitempty"`
	DateTimeOriginal string   `json:"date_time_original,omitempty"`
	GPSLatitude      *float64 `json:"gps_latitude,omitempty"`
	GPSLongitude     *float64 `json:"gps_longitude,omitempty"`
	GPSAltitude      *float64 `json:"gps_altitude,omitempty"`
	HasGPS           bool     `json:"has_gps"`
	Source           string   `json:"source,omitempty"`
}

// ErrNoEXIFData indicates the image does not contain an EXIF APP1/TIFF segment.
var ErrNoEXIFData = errors.New("no EXIF metadata found in image")

const maxEXIFDownloadBytes = 64 * 1024 // 64 KiB is sufficient for JPEG APP1 EXIF header

// ExtractEXIFFromURL performs a bounded ranged HTTP GET to extract EXIF metadata from a remote JPEG.
func ExtractEXIFFromURL(ctx context.Context, mediaURL string) (*EXIFMetadata, error) {
	u := strings.TrimSpace(mediaURL)
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return nil, ErrNoEXIFData
	}

	reqCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", maxEXIFDownloadBytes-1))

	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil, fmt.Errorf("unexpected status %d fetching media header", resp.StatusCode)
	}

	buf, err := io.ReadAll(io.LimitReader(resp.Body, maxEXIFDownloadBytes))
	if err != nil {
		return nil, err
	}

	meta, err := ExtractEXIFFromBytes(buf)
	if err != nil {
		return nil, err
	}
	meta.Source = "url_header_extract"
	return meta, nil
}

// ExtractEXIFFromBytes parses JPEG APP1 EXIF or raw TIFF headers to extract GPS & camera metadata.
func ExtractEXIFFromBytes(data []byte) (*EXIFMetadata, error) {
	if len(data) < 8 {
		return nil, ErrNoEXIFData
	}

	var tiffData []byte
	if data[0] == 0xFF && data[1] == 0xD8 {
		// JPEG stream: scan for APP1 (0xFF 0xE1) containing "Exif\x00\x00"
		pos := 2
		for pos+4 <= len(data) {
			if data[pos] != 0xFF {
				break
			}
			// Skip fill bytes
			for pos < len(data) && data[pos] == 0xFF {
				pos++
			}
			if pos >= len(data) {
				break
			}
			marker := data[pos]
			pos++
			if marker == 0xD9 || marker == 0xDA { // EOI or SOS
				break
			}
			if pos+2 > len(data) {
				break
			}
			segLen := int(binary.BigEndian.Uint16(data[pos : pos+2]))
			if segLen < 2 || pos+segLen > len(data) {
				// Partial ranged buffer might truncate a later segment; handle APP1 if complete enough
				if marker == 0xE1 && pos+8 <= len(data) && bytes.Equal(data[pos+2:pos+8], []byte("Exif\x00\x00")) {
					tiffData = data[pos+8:]
					break
				}
				break
			}
			if marker == 0xE1 && segLen >= 8 && bytes.Equal(data[pos+2:pos+8], []byte("Exif\x00\x00")) {
				tiffData = data[pos+8 : pos+segLen]
				break
			}
			pos += segLen
		}
	} else if (data[0] == 'I' && data[1] == 'I') || (data[0] == 'M' && data[1] == 'M') {
		tiffData = data
	}

	if len(tiffData) < 8 {
		return nil, ErrNoEXIFData
	}

	var order binary.ByteOrder
	switch string(tiffData[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return nil, ErrNoEXIFData
	}

	if order.Uint16(tiffData[2:4]) != 42 {
		return nil, ErrNoEXIFData
	}

	ifd0Offset := int(order.Uint32(tiffData[4:8]))
	if ifd0Offset < 8 || ifd0Offset+2 > len(tiffData) {
		return nil, ErrNoEXIFData
	}

	meta := &EXIFMetadata{Source: "embedded_exif"}
	var exifIFDOffset, gpsIFDOffset int

	parseIFD(tiffData, ifd0Offset, order, func(tag uint16, typ uint16, count uint32, valBytes []byte, valOffset int) {
		switch tag {
		case 0x010F: // Make
			meta.Make = readEXIFASCII(tiffData, count, valBytes, valOffset)
		case 0x0110: // Model
			meta.Model = readEXIFASCII(tiffData, count, valBytes, valOffset)
		case 0x8769: // ExifIFDPointer
			exifIFDOffset = int(readEXIFUint32(order, typ, valBytes))
		case 0x8825: // GPSInfoIFDPointer
			gpsIFDOffset = int(readEXIFUint32(order, typ, valBytes))
		}
	})

	if exifIFDOffset >= 8 && exifIFDOffset+2 <= len(tiffData) {
		parseIFD(tiffData, exifIFDOffset, order, func(tag uint16, typ uint16, count uint32, valBytes []byte, valOffset int) {
			if tag == 0x9003 { // DateTimeOriginal
				meta.DateTimeOriginal = readEXIFASCII(tiffData, count, valBytes, valOffset)
			}
		})
	}

	if gpsIFDOffset >= 8 && gpsIFDOffset+2 <= len(tiffData) {
		var latRef, lonRef string
		var latVals, lonVals []float64
		var altVal *float64
		var altRef byte

		parseIFD(tiffData, gpsIFDOffset, order, func(tag uint16, typ uint16, count uint32, valBytes []byte, valOffset int) {
			switch tag {
			case 0x0001: // GPSLatitudeRef
				latRef = strings.ToUpper(strings.TrimSpace(readEXIFASCII(tiffData, count, valBytes, valOffset)))
			case 0x0002: // GPSLatitude
				latVals = readEXIFRationals(tiffData, order, count, valOffset)
			case 0x0003: // GPSLongitudeRef
				lonRef = strings.ToUpper(strings.TrimSpace(readEXIFASCII(tiffData, count, valBytes, valOffset)))
			case 0x0004: // GPSLongitude
				lonVals = readEXIFRationals(tiffData, order, count, valOffset)
			case 0x0005: // GPSAltitudeRef
				if len(valBytes) > 0 {
					altRef = valBytes[0]
				}
			case 0x0006: // GPSAltitude
				if rats := readEXIFRationals(tiffData, order, count, valOffset); len(rats) >= 1 {
					v := rats[0]
					altVal = &v
				}
			}
		})

		if len(latVals) == 3 && len(lonVals) == 3 {
			lat := dmsToDecimal(latVals[0], latVals[1], latVals[2], latRef == "S")
			lon := dmsToDecimal(lonVals[0], lonVals[1], lonVals[2], lonRef == "W")
			if !math.IsNaN(lat) && !math.IsNaN(lon) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
				lat = math.Round(lat*1e7) / 1e7
				lon = math.Round(lon*1e7) / 1e7
				meta.GPSLatitude = &lat
				meta.GPSLongitude = &lon
				meta.HasGPS = true
			}
		}
		if altVal != nil {
			a := *altVal
			if altRef == 1 {
				a = -a
			}
			a = math.Round(a*100) / 100
			meta.GPSAltitude = &a
		}
	}

	return meta, nil
}

// MarshalJSONBytes marshals EXIFMetadata into JSONB-ready bytes.
func (m *EXIFMetadata) MarshalJSONBytes() []byte {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}

func parseIFD(tiff []byte, offset int, order binary.ByteOrder, fn func(tag, typ uint16, count uint32, valBytes []byte, valOffset int)) {
	if offset < 0 || offset+2 > len(tiff) {
		return
	}
	numEntries := int(order.Uint16(tiff[offset : offset+2]))
	entryStart := offset + 2
	for i := 0; i < numEntries; i++ {
		pos := entryStart + i*12
		if pos+12 > len(tiff) {
			break
		}
		tag := order.Uint16(tiff[pos : pos+2])
		typ := order.Uint16(tiff[pos+2 : pos+4])
		count := order.Uint32(tiff[pos+4 : pos+8])
		valBytes := tiff[pos+8 : pos+12]
		valOffset := int(order.Uint32(valBytes))
		fn(tag, typ, count, valBytes, valOffset)
	}
}

func readEXIFUint32(order binary.ByteOrder, typ uint16, valBytes []byte) uint32 {
	if len(valBytes) < 4 {
		return 0
	}
	if typ == 3 { // SHORT
		return uint32(order.Uint16(valBytes[:2]))
	}
	return order.Uint32(valBytes)
}

func readEXIFASCII(tiff []byte, count uint32, valBytes []byte, valOffset int) string {
	var raw []byte
	if count <= 4 {
		n := int(count)
		if n > len(valBytes) {
			n = len(valBytes)
		}
		raw = valBytes[:n]
	} else if valOffset >= 0 && valOffset+int(count) <= len(tiff) {
		raw = tiff[valOffset : valOffset+int(count)]
	}
	return strings.TrimRight(string(raw), "\x00 ")
}

func readEXIFRationals(tiff []byte, order binary.ByteOrder, count uint32, valOffset int) []float64 {
	if count == 0 || count > 16 || valOffset < 0 {
		return nil
	}
	totalBytes := int(count) * 8
	if valOffset+totalBytes > len(tiff) {
		return nil
	}
	res := make([]float64, 0, count)
	for i := 0; i < int(count); i++ {
		p := valOffset + i*8
		num := order.Uint32(tiff[p : p+4])
		den := order.Uint32(tiff[p+4 : p+8])
		if den == 0 {
			res = append(res, 0)
		} else {
			res = append(res, float64(num)/float64(den))
		}
	}
	return res
}

func dmsToDecimal(deg, min, sec float64, negative bool) float64 {
	val := deg + min/60.0 + sec/3600.0
	if negative {
		val = -val
	}
	return val
}
