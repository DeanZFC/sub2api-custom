package service

import coderws "github.com/coder/websocket"

// restoreSearch uses the restorer installed for this response.create only.
// Search buffers the proxy's arguments until output_item.done, so an input
// frame can yield zero or one client frames. Only custom tools can emit more.
func (h *siwcWSHistory) restoreSearch(payload []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.search == nil || len(payload) == 0 {
		return payload, nil
	}
	events, _, err := h.search.RestoreEvent(payload)
	if openAIWSPassthroughIsTerminalOutput(payload) {
		// Release any partial argument buffers. Only observe, after a
		// successful write, may commit the response ID for continuation.
		h.search = nil
	}
	if err != nil || len(events) > 1 {
		return nil, NewOpenAIWSClientCloseError(coderws.StatusInternalError, "Invalid upstream tool event", nil)
	}
	if len(events) == 0 {
		return nil, nil
	}
	return events[0], nil
}
