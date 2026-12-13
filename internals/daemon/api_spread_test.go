// Copyright (c) 2026 Canonical Ltd
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License version 3 as
// published by the Free Software Foundation.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package daemon

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"

	. "gopkg.in/check.v1"

	"github.com/holmanb/devserver/internals/overlord/buildteststate"
	"github.com/holmanb/devserver/internals/overlord/state"
)

// createTestTarballData creates a minimal .tar.gz as a byte slice.
func createTestTarballData(c *C, files map[string]string) []byte {
	buf := &bytes.Buffer{}
	gzw := gzip.NewWriter(buf)
	tw := tar.NewWriter(gzw)

	for name, content := range files {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(content)),
		}
		err := tw.WriteHeader(hdr)
		c.Assert(err, IsNil)
		_, err = tw.Write([]byte(content))
		c.Assert(err, IsNil)
	}

	err := tw.Close()
	c.Assert(err, IsNil)
	err = gzw.Close()
	c.Assert(err, IsNil)

	return buf.Bytes()
}

// buildJobRequest builds a multipart build/test request with the given
// metadata and tarball data.
func buildJobRequest(c *C, path string, metadata any, tarballData []byte) (*http.Request, *bytes.Buffer) {
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)

	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/json"},
		"Content-Disposition": {`form-data; name="request"`},
	})
	c.Assert(err, IsNil)
	err = json.NewEncoder(part).Encode(metadata)
	c.Assert(err, IsNil)

	sourcePart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/gzip"},
		"Content-Disposition": {`form-data; name="source"; filename="source.tar.gz"`},
	})
	c.Assert(err, IsNil)
	_, err = io.Copy(sourcePart, bytes.NewReader(tarballData))
	c.Assert(err, IsNil)
	mw.Close()

	req, err := http.NewRequest("POST", path, body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req, body
}

func (s *apiSuite) TestPostSnapcraftBadContentType(c *C) {
	req, err := http.NewRequest("POST", "/v1/snapcraft", bytes.NewBufferString("data"))
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(apiCmd("/v1/snapcraft"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Status, Equals, 400)
	c.Check(rsp.Result, NotNil)
	result := rsp.Result.(map[string]any)
	c.Check(result["message"], Matches, "must use multipart/form-data.*")
}

func (s *apiSuite) TestPostSnapcraftInvalidBoundary(c *C) {
	req, err := http.NewRequest("POST", "/v1/snapcraft", bytes.NewBufferString("data"))
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "multipart/form-data; boundary=short")

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(apiCmd("/v1/snapcraft"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Status, Equals, 400)
	c.Check(rsp.Result, NotNil)
	result := rsp.Result.(map[string]any)
	c.Check(result["message"], Matches, "invalid boundary.*")
}

func (s *apiSuite) TestPostSnapcraftMissingMetadata(c *C) {
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	// Only write a source part, no metadata part.
	sourcePart, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/gzip"},
		"Content-Disposition": {`form-data; name="source"; filename="source.tar.gz"`},
	})
	c.Assert(err, IsNil)
	_, err = io.Copy(sourcePart, bytes.NewBufferString("fake tarball"))
	c.Assert(err, IsNil)
	mw.Close()

	req, err := http.NewRequest("POST", "/v1/snapcraft", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(apiCmd("/v1/snapcraft"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
}

func (s *apiSuite) TestPostSnapcraftMissingSource(c *C) {
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)

	// Write metadata part only.
	part, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":        {"application/json"},
		"Content-Disposition": {`form-data; name="request"`},
	})
	c.Assert(err, IsNil)
	err = json.NewEncoder(part).Encode(&jobMetadata{})
	c.Assert(err, IsNil)
	mw.Close()

	req, err := http.NewRequest("POST", "/v1/snapcraft", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", mw.FormDataContentType())

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(apiCmd("/v1/snapcraft"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
}

func (s *apiSuite) TestPostSnapcraftInvalidTimeout(c *C) {
	tarballData := createTestTarballData(c, map[string]string{"hello.txt": "hello"})
	req, _ := buildJobRequest(c, "/v1/snapcraft", &jobMetadata{Timeout: "not-a-duration"}, tarballData)

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(apiCmd("/v1/snapcraft"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Status, Equals, 400)
	c.Check(rsp.Result, NotNil)
	result := rsp.Result.(map[string]any)
	c.Check(result["message"], Matches, "invalid timeout.*")
}

func (s *apiSuite) TestPostSnapcraftSuccess(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	tarballData := createTestTarballData(c, map[string]string{"hello.txt": "hello"})
	req, _ := buildJobRequest(c, "/v1/snapcraft", &jobMetadata{}, tarballData)

	cmd := apiCmd("/v1/snapcraft")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusAccepted)

	// Parse the async response.
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Type, Equals, ResponseTypeAsync)
	c.Check(rsp.Change, Not(Equals), "")

	// Verify the change was created in state.
	st := d.overlord.State()
	st.Lock()
	chg := st.Change(rsp.Change)
	c.Assert(chg, NotNil)
	c.Check(chg.Kind(), Equals, "snapcraft")
	st.Unlock()
}

func (s *apiSuite) TestPostSnapcraftWithTimeout(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	tarballData := createTestTarballData(c, map[string]string{"hello.txt": "hello"})
	req, _ := buildJobRequest(c, "/v1/snapcraft", &jobMetadata{Timeout: "5m"}, tarballData)

	cmd := apiCmd("/v1/snapcraft")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSnapcraft(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusAccepted)
}

func (s *apiSuite) TestPostSpreadBadContentType(c *C) {
	req, err := http.NewRequest("POST", "/v1/spread", bytes.NewBufferString("data"))
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "text/plain")

	rec := httptest.NewRecorder()
	handler := v1PostSpread(apiCmd("/v1/spread"), req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Status, Equals, 400)
	c.Check(rsp.Result, NotNil)
	result := rsp.Result.(map[string]any)
	c.Check(result["message"], Matches, "must use multipart/form-data or application/json.*")
}

func (s *apiSuite) TestPostSpreadRefUnknownBuild(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	body := bytes.NewBufferString(`{"build": "1234"}`)
	req, err := http.NewRequest("POST", "/v1/spread", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "application/json")

	cmd := apiCmd("/v1/spread")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSpread(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusNotFound)
}

func (s *apiSuite) TestPostSpreadRefNotDone(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	// Create a snapcraft change directly in state, in DoStatus.
	st := d.overlord.State()
	st.Lock()
	ts, err := buildteststate.Snapcraft(st, &buildteststate.SnapcraftArgs{SourceTarball: "/dev/null"})
	c.Assert(err, IsNil)
	chg := st.NewChange("snapcraft", "Build source with snapcraft")
	chg.AddAll(ts)
	st.Unlock()

	body := bytes.NewBufferString(`{"build": "` + chg.ID() + `"}`)
	req, err := http.NewRequest("POST", "/v1/spread", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "application/json")

	cmd := apiCmd("/v1/spread")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSpread(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusConflict)
}

func (s *apiSuite) TestPostSpreadRefNotABuild(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	// Create a spread change directly in state (kind "spread", not "snapcraft").
	st := d.overlord.State()
	st.Lock()
	ts, err := buildteststate.Spread(st, &buildteststate.SpreadArgs{SnapcraftID: "nonexistent"})
	c.Assert(err, IsNil)
	chg := st.NewChange("spread", "Run spread tests")
	chg.AddAll(ts)
	st.Unlock()

	body := bytes.NewBufferString(`{"build": "` + chg.ID() + `"}`)
	req, err := http.NewRequest("POST", "/v1/spread", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "application/json")

	cmd := apiCmd("/v1/spread")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSpread(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
}

func (s *apiSuite) TestPostSpreadMissingBuildField(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	body := bytes.NewBufferString(`{}`)
	req, err := http.NewRequest("POST", "/v1/spread", body)
	c.Assert(err, IsNil)
	req.Header.Set("Content-Type", "application/json")

	cmd := apiCmd("/v1/spread")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSpread(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
}

func (s *apiSuite) TestPostSpreadSourceSuccess(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	tarballData := createTestTarballData(c, map[string]string{"hello.txt": "hello"})
	req, _ := buildJobRequest(c, "/v1/spread", &jobMetadata{}, tarballData)

	cmd := apiCmd("/v1/spread")
	cmd.d = d

	rec := httptest.NewRecorder()
	handler := v1PostSpread(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusAccepted)

	// Parse the async response.
	var rsp resp
	c.Assert(json.NewDecoder(rec.Body).Decode(&rsp), IsNil)
	c.Check(rsp.Type, Equals, ResponseTypeAsync)
	c.Check(rsp.Change, Not(Equals), "")

	// Verify the change was created in state.
	st := d.overlord.State()
	st.Lock()
	chg := st.Change(rsp.Change)
	c.Assert(chg, NotNil)
	c.Check(chg.Kind(), Equals, "spread")
	st.Unlock()
}

func (s *apiSuite) TestGetSnapcraftSnapNotFound(c *C) {
	d := s.daemon(c)

	req, err := http.NewRequest("GET", "/v1/snapcraft/1234/snap", nil)
	c.Assert(err, IsNil)

	cmd := apiCmd("/v1/snapcraft/{id}/snap")
	cmd.d = d
	s.vars = map[string]string{"id": "1234"}

	rec := httptest.NewRecorder()
	handler := v1GetSnapcraftSnap(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusNotFound)
}

func (s *apiSuite) TestGetSnapcraftSnapNotABuild(c *C) {
	d := s.daemon(c)

	// Create a spread change directly in state.
	st := d.overlord.State()
	st.Lock()
	ts, err := buildteststate.Spread(st, &buildteststate.SpreadArgs{SnapcraftID: "nonexistent"})
	c.Assert(err, IsNil)
	chg := st.NewChange("spread", "Run spread tests")
	chg.AddAll(ts)
	st.Unlock()

	req, err := http.NewRequest("GET", "/v1/builds/"+chg.ID()+"/snap", nil)
	c.Assert(err, IsNil)

	cmd := apiCmd("/v1/snapcraft/{id}/snap")
	cmd.d = d
	s.vars = map[string]string{"id": chg.ID()}

	rec := httptest.NewRecorder()
	handler := v1GetSnapcraftSnap(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusBadRequest)
}

func (s *apiSuite) TestGetSnapcraftSnapNoArtifact(c *C) {
	d := s.daemon(c)
	s.startOverlord()

	// Create a snapcraft change directly in state, marked done with no
	// snap-path in api-data.
	st := d.overlord.State()
	st.Lock()
	ts, err := buildteststate.Snapcraft(st, &buildteststate.SnapcraftArgs{SourceTarball: "/dev/null"})
	c.Assert(err, IsNil)
	chg := st.NewChange("snapcraft", "Build source with snapcraft")
	chg.AddAll(ts)
	for _, t := range chg.Tasks() {
		t.Set("api-data", map[string]any{"exit-code": 0})
		t.SetStatus(state.DoneStatus)
	}
	chg.SetStatus(state.DoneStatus)
	st.Unlock()

	req, err := http.NewRequest("GET", "/v1/builds/"+chg.ID()+"/snap", nil)
	c.Assert(err, IsNil)

	cmd := apiCmd("/v1/snapcraft/{id}/snap")
	cmd.d = d
	s.vars = map[string]string{"id": chg.ID()}

	rec := httptest.NewRecorder()
	handler := v1GetSnapcraftSnap(cmd, req, nil)
	handler.ServeHTTP(rec, req)

	c.Check(rec.Code, Equals, http.StatusNotFound)
}
