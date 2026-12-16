// SPDX-FileCopyrightText: 2021 Open Networking Foundation <info@opennetworking.org>
//
// SPDX-License-Identifier: Apache-2.0
//

package provision

import (
	"bytes"
	"context"
	"fmt"
	"sync"
)

const (
	add_op = iota
	modify_op
	delete_op
	replace_op // delete what the webui has, then add
)

const (
	device_group = iota
	network_slice
	subscriber
)

const httpProtocol = "http://"

type configMessage struct {
	msgPtr   *bytes.Buffer
	delivery *delivery
	name     string
	msgType  int
	msgOp    int
}

// delivery is how the dispatcher of a message follows it.
type delivery struct {
	// ctx ends the retries when it is done.
	ctx context.Context
	// wg is done when the message is, accepted or not.
	wg *sync.WaitGroup
	// accepted is called before that if the webui accepted the message.
	accepted func()
}

func (msg configMessage) String() string {
	var msgType, msgOp string
	switch msg.msgOp {
	case add_op:
		msgOp = "add_op"
	case modify_op:
		msgOp = "modify_op"
	case delete_op:
		msgOp = "delete_op"
	case replace_op:
		msgOp = "replace_op"
	}

	switch msg.msgType {
	case device_group:
		msgType = "device-group"
	case network_slice:
		msgType = "network-slice"
	case subscriber:
		msgType = "subscriber"
	}
	return fmt.Sprintf("config msg name [%v], type [%v], op [%v]", msg.name, msgType, msgOp)
}

// MsgChan carries the configuration messages from the dispatchers to SendMessage.
var MsgChan chan configMessage

// InitMsgChan creates MsgChan.
func InitMsgChan() { MsgChan = make(chan configMessage, 100) }
