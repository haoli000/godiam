// Copyright (c) 2026 Hao Li
// SPDX-License-Identifier: BSD-3-Clause

package message_test

import (
	"fmt"

	"github.com/haoli000/godiam/pkg/proto/message"
	"github.com/haoli000/godiam/pkg/proto/types"
)

func ExampleNewRequest() {
	msg := message.NewRequest(types.CmdCodeCreditControl, types.AppIDCreditControl)
	msg.AddAVP(message.NewUTF8StringAVP(types.AVPCodeSessionID, types.AVPFlagMandatory, "session123"))
	msg.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginHost, types.AVPFlagMandatory, "client.example.com"))
	msg.AddAVP(message.NewDiameterIdentityAVP(types.AVPCodeOriginRealm, types.AVPFlagMandatory, "example.com"))
	data, err := msg.Encode()
	if err != nil {
		panic(err)
	}
	decoded, err := message.DecodeMessage(data)
	if err != nil {
		panic(err)
	}
	originHost, _ := decoded.GetOriginHost()
	fmt.Printf("Origin-Host: %s\n", originHost)
	// Output: Origin-Host: client.example.com
}
