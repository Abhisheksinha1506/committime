package command

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"time"

	"github.com/hashicorp/errwrap"
)

// TimerInfo represents the JSON payload returned by the daemon's timers.info endpoint.
type TimerInfo struct {
	Failed       string        `json:"failed"`
	Paused       bool          `json:"paused"`
	Dir          string        `json:"conf_path"`
	Latency      time.Duration `json:"latency"`
	Timeout      time.Duration `json:"timeout"`
	MBU          time.Duration `json:"mbu"`
	TimeVal      time.Duration `json:"time"`
	HumanTimeVal time.Duration `json:"human_time"`
	AITimeVal    time.Duration `json:"ai_time"`
	Source       string        `json:"source,omitempty"`
}

func (t *TimerInfo) HasFailed() string {
	return t.Failed
}

func (t *TimerInfo) IsPaused() bool {
	return t.Paused
}

func (t *TimerInfo) Time() time.Duration {
	return t.TimeVal
}

func (t *TimerInfo) HumanTime() time.Duration {
	return t.HumanTimeVal
}

func (t *TimerInfo) AITime() time.Duration {
	return t.AITimeVal
}

var ErrRequestFailed = errors.New("Couldn't reach background service, did you install it using 'committime install'?")
var ErrTimerNotFound = errors.New("Couldn't find timer for this project, did you start one using 'committime init' or 'committime start'?")

type Client struct {
	endpoint string
	*http.Client
}

func NewClient() *Client {
	return NewClientWithEndpoint("http://127.0.0.1:3838")
}

func NewClientWithEndpoint(endpoint string) *Client {
	return &Client{
		endpoint: strings.TrimRight(endpoint, "/"),
		Client:   &http.Client{},
	}
}

func (c *Client) Call(method string, params url.Values) ([]byte, error) {
	loc := fmt.Sprintf("%s/api/%s?%s", c.endpoint, method, params.Encode())
	resp, err := c.Get(loc)
	if err != nil {
		return nil, ErrRequestFailed
	}

	body := bytes.NewBuffer(nil)
	defer resp.Body.Close()
	_, err = io.Copy(body, resp.Body)
	if err != nil {
		return body.Bytes(), errwrap.Wrapf(fmt.Sprintf("Failed to buffer response body: {{err}}"), err)
	}

	if resp.StatusCode > 299 {
		errresp := &struct {
			Error string
		}{}

		err := json.Unmarshal(body.Bytes(), &errresp)
		if err != nil || errresp.Error == "" {
			return body.Bytes(), fmt.Errorf("Unexpected StatusCode returned from Deamon: '%d', body: '%s'", resp.StatusCode, body.String())
		} else if strings.Contains(errresp.Error, "No known timer") {
			return body.Bytes(), ErrTimerNotFound
		}

		return body.Bytes(), errors.New(errresp.Error)
	}

	return body.Bytes(), nil
}

func (c *Client) Info() (map[string]interface{}, error) {
	data, err := c.Call("", url.Values{})
	if err != nil {
		return nil, err
	}

	v := map[string]interface{}{}
	err = json.Unmarshal(data, &v)
	if err != nil {
		return nil, errwrap.Wrapf(fmt.Sprintf("Failed to deserialize '%s' into map: {{err}}", data), err)
	}

	return v, nil
}

func (c *Client) CreateTimer(dir string) error {
	params := url.Values{}
	params.Set("dir", dir)

	_, err := c.Call("timers.create", params)
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) DeleteTimer(dir string) error {
	params := url.Values{}
	params.Set("dir", dir)

	_, err := c.Call("timers.delete", params)
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) ResetTimer(dir string) error {
	params := url.Values{}
	params.Set("dir", dir)

	_, err := c.Call("timers.reset", params)
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) PauseTimer(dir string) error {
	params := url.Values{}
	params.Set("dir", dir)

	_, err := c.Call("timers.pause", params)
	if err != nil {
		return err
	}

	return nil
}

func (c *Client) AddTimerTime(dir, source string, d time.Duration) error {
	params := url.Values{}
	params.Set("dir", dir)
	if source != "" {
		params.Set("source", source)
	}
	if d > 0 {
		params.Set("duration", d.String())
	}

	_, err := c.Call("timers.add", params)
	return err
}

func (c *Client) ReadTimer(dir string) (*TimerInfo, error) {
	timers := []*TimerInfo{}
	params := url.Values{}
	params.Set("dir", dir)

	data, err := c.Call("timers.info", params)
	if err != nil {
		return nil, err
	}

	err = json.Unmarshal(data, &timers)
	if err != nil {
		return nil, errwrap.Wrapf(fmt.Sprintf("Failed to deserialize '%s' into a list of timers: {{err}}", data), err)
	}

	if len(timers) < 1 {
		return nil, fmt.Errorf("Expected at least one timer from the daemon")
	}

	return timers[0], nil
}
