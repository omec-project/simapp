// SPDX-FileCopyrightText: 2021 Open Networking Foundation <info@opennetworking.org>
//
// SPDX-License-Identifier: Apache-2.0
//

package provision

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/omec-project/simapp/internal/factory"
	"github.com/omec-project/simapp/internal/logger"
)

var (
	errConflict = errors.New("the webui answered with a conflict")
	errNotFound = errors.New("the webui answered with not found")
)

// SendMessage pushes the messages of msgChan to the webui.
func SendMessage(msgChan chan configMessage, subProvisionEndpt factory.SubProvisionEndpt) {
	var devGroupHttpend string
	var networkSliceHttpend string
	var subscriberHttpend string

	logger.SimappLog.Infof("subscriber provision endpoint in sendMessage: %s:%s", subProvisionEndpt.Addr, subProvisionEndpt.Port)

	ip := strings.TrimSpace(subProvisionEndpt.Addr)

	logger.SimappLog.Infoln("webui running at", ip)
	devGroupHttpend = httpProtocol + ip + ":" + subProvisionEndpt.Port + "/config/v1/device-group/"
	logger.SimappLog.Infoln("device trigger http endpoint", devGroupHttpend)
	networkSliceHttpend = httpProtocol + ip + ":" + subProvisionEndpt.Port + "/config/v1/network-slice/"
	logger.SimappLog.Infoln("network slice http endpoint", networkSliceHttpend)
	subscriberHttpend = httpProtocol + ip + ":" + subProvisionEndpt.Port + "/api/subscriber/imsi-"
	logger.SimappLog.Infoln("subscriber http endpoint", subscriberHttpend)

	// Create a worker pool with configurable max concurrent requests
	maxWorkers := factory.SimappConfig.Configuration.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 50
	}
	var wg sync.WaitGroup
	semaphore := make(chan struct{}, maxWorkers)

	logger.SimappLog.Infof("starting message processor with %d parallel workers", maxWorkers)

	for msg := range msgChan {
		wg.Add(1)
		semaphore <- struct{}{} // Acquire semaphore

		go func(msg configMessage) {
			defer wg.Done()
			defer func() { <-semaphore }() // Release semaphore

			var httpend string
			logger.SimappLog.Debugln("received message from channel", msg)
			switch msg.msgType {
			case device_group:
				httpend = devGroupHttpend + msg.name
			case network_slice:
				httpend = networkSliceHttpend + msg.name
			case subscriber:
				httpend = subscriberHttpend + msg.name
			}
			ctx := context.Background()
			if msg.delivery != nil {
				defer msg.delivery.wg.Done()
				ctx = msg.delivery.ctx
			}
			if err := deliver(ctx, msg, httpend); err != nil {
				logger.SimappLog.Errorf("%v to %v failed: %v", msg.String(), httpend, err)
			} else if msg.delivery != nil {
				msg.delivery.accepted()
			}
		}(msg)
	}

	// Wait for all goroutines to complete before exiting
	wg.Wait()
	logger.SimappLog.Infoln("all messages processed, message sender shutting down")
}

// deliver sends a message until the webui answers it or ctx is done. It returns an error unless the
// webui accepted the message.
func deliver(ctx context.Context, msg configMessage, httpend string) error {
	logger.SimappLog.Infof("message [%v] to %v", msg.String(), httpend)
	body := msg.msgPtr.Bytes()
	switch msg.msgOp {
	case modify_op:
		return request(ctx, http.MethodPut, httpend, body)
	case delete_op:
		return requestDelete(ctx, httpend, body)
	case replace_op:
		if err := requestDelete(ctx, httpend, []byte(`""`)); err != nil {
			return err
		}
	}
	err := request(ctx, http.MethodPost, httpend, body)
	if !errors.Is(err, errConflict) {
		return err
	}
	if msg.msgType == subscriber {
		return nil // a subscriber the webui has is not modified
	}
	return request(ctx, http.MethodPut, httpend, body)
}

// requestDelete does not fail if there is nothing to delete.
func requestDelete(ctx context.Context, httpend string, body []byte) error {
	if err := request(ctx, http.MethodDelete, httpend, body); !errors.Is(err, errNotFound) {
		return err
	}
	return nil
}

func request(ctx context.Context, method, httpend string, body []byte) error {
	// The request does not end with ctx, only its retries do: see sendHttpReqMsg.
	req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), method, httpend, bytes.NewReader(body))
	if err != nil {
		return err
	}
	// set the request header Content-Type for json
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rsp, err := sendHttpReqMsg(ctx, req)
	if rsp != nil {
		if closeErr := rsp.Body.Close(); closeErr != nil {
			logger.SimappLog.Errorln(closeErr)
		}
		switch rsp.StatusCode {
		case http.StatusConflict:
			return errConflict
		case http.StatusNotFound:
			return errNotFound
		}
	}
	if err != nil {
		return err
	}
	logger.SimappLog.Infof("message %s %v to %v success", method, rsp.StatusCode, httpend)
	return nil
}
