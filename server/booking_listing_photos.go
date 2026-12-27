package main

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
)

// Decode and re-encode approved photos. Never publish EXIF, a private URL,
// or a reference to guest, inspection or job media.
func (a *app) uploadListingPhoto(w http.ResponseWriter, r *http.Request, u user) {
	property := r.URL.Query().Get("propertyId")
	if !validID(property) || u.Role != "manager" || r.Header.Get("X-Reve-Profile") != u.ID {
		missing(w)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 3<<20))
	cfg, kind, decodeErr := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || decodeErr != nil || (kind != "jpeg" && kind != "png") || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 8000000 {
		writeError(w, 400, "Use a JPEG or PNG up to 3 MiB, 4096 px per side and 8 megapixels.")
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	var buf bytes.Buffer
	if err != nil || jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}) != nil || buf.Len() > 4<<20 {
		writeError(w, 400, "Choose a smaller valid JPEG or PNG.")
		return
	}
	var id string
	err = a.db.QueryRow(r.Context(), `INSERT INTO booking_listing_photos(admin_id,property_id,jpeg)
		SELECT user_id,property_id,$3 FROM property_members WHERE user_id=$1 AND property_id=$2 RETURNING id`, u.ID, property, buf.Bytes()).Scan(&id)
	writeRecord(w, map[string]string{"id": id}, err)
}

func (a *app) listingPhoto(w http.ResponseWriter, r *http.Request, u user) {
	id, ok := checkedPathID(w, r)
	if !ok {
		return
	}
	if u.Role != "manager" {
		missing(w)
		return
	}
	var data []byte
	err := a.db.QueryRow(r.Context(), `SELECT jpeg FROM booking_listing_photos p JOIN property_members m
		ON m.property_id=p.property_id AND m.user_id=p.admin_id WHERE p.id=$1 AND p.admin_id=$2`, id, u.ID).Scan(&data)
	writeListingPhoto(w, data, err)
}

func writeListingPhoto(w http.ResponseWriter, data []byte, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		writeRecord(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Write(data)
}
