// Copyright 2026 RelyChan Pte. Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package middlewares

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/relychan/gocompress"
	"github.com/relychan/gohttps/httputils"
	"github.com/relychan/goutils/httperror"
	"github.com/relychan/goutils/httpheader"
)

// Decompress decodes the request body as described by the Content-Encoding header.
//
// Following RFC 9110 section 8.4, every value of the header is a layer of encoding,
// listed in the order it was applied: "gzip, zstd" and two separate headers
// "gzip" and "zstd" both mean the body was gzipped and then compressed with zstd.
// The layers are removed in reverse order. The number of layers is limited by
// gocompress.DefaultMaxEncodingLayers.
//
// Responds with 415 Unsupported Media Type if an encoding is not supported, and
// with 400 Bad Request if the header is invalid or the body cannot be decoded.
// After decoding, the Content-Encoding header is removed and the request's
// ContentLength is set to -1 (unknown), since both described the encoded body.
//
// Place a body size limit (see MaxBodySize) after this middleware so that the
// limit applies to the decompressed body.
func Decompress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
			next.ServeHTTP(w, r)

			return
		}

		requestEncodings := r.Header.Values(httpheader.ContentEncoding)
		if len(requestEncodings) == 0 {
			next.ServeHTTP(w, r)

			return
		}

		contentEncoding := requestEncodings[0]
		if len(requestEncodings) > 1 {
			contentEncoding = strings.Join(requestEncodings, ", ")
		}

		formats, err := gocompress.Default.ParseContentEncoding(contentEncoding)
		if err != nil {
			if errors.Is(err, gocompress.ErrUnsupportedCompressionFormat) {
				respondUnsupportedContentEncoding(w, r, contentEncoding)
			} else {
				respondDecompressionError(w, r, err)
			}

			return
		}

		// Only identity or empty values: the body is not encoded.
		if len(formats) == 0 {
			next.ServeHTTP(w, r)

			return
		}

		decompressedBody, err := gocompress.Default.DecompressFormat(r.Body, formats...)
		if err != nil {
			respondDecompressionError(w, r, err)

			return
		}

		r.Body = decompressedBody
		r.ContentLength = -1
		r.Header.Del(httpheader.ContentEncoding)

		next.ServeHTTP(w, r)
	})
}

func respondUnsupportedContentEncoding(
	w http.ResponseWriter,
	r *http.Request,
	contentEncoding string,
) {
	statusCode := http.StatusUnsupportedMediaType
	body := httperror.NewHTTPError(
		statusCode,
		"Content-Encoding "+contentEncoding+" is unsupported",
	)

	body.Instance = r.URL.Path

	writeErr := httputils.WriteResponseJSON(w, statusCode, body)
	if writeErr != nil {
		httputils.GetRequestLogger(r).Error(
			"failed to write response",
			slog.String("error", writeErr.Error()),
		)
	}
}

func respondDecompressionError(
	w http.ResponseWriter,
	r *http.Request,
	err error,
) {
	body := httperror.NewBadRequestError(httperror.ValidationError{
		Detail: err.Error(),
	})
	body.Instance = r.URL.Path

	writeErr := httputils.WriteResponseJSON(w, body.Status, body)
	if writeErr != nil {
		httputils.GetRequestLogger(r).Error(
			"failed to write response",
			slog.String("error", writeErr.Error()),
		)
	}
}
