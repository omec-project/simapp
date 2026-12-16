// SPDX-FileCopyrightText: 2021 Open Networking Foundation <info@opennetworking.org>
//
// SPDX-License-Identifier: Apache-2.0
//

package provision

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/omec-project/simapp/internal/factory"
	"github.com/omec-project/simapp/internal/logger"
)

func dispatchSubscriber(imsi int, subscribers *factory.Subscriber, msgOp int, d *delivery) {
	subscriberCopy := *subscribers
	subscriberCopy.UeId = fmt.Sprintf("%015d", imsi)
	logger.SimappLog.Debugln("ueId", subscriberCopy.UeId)
	var body any = &subscriberCopy
	if msgOp == delete_op {
		body = ""
	}
	b, err := json.Marshal(body)
	if err != nil {
		logger.SimappLog.Errorln("error in marshal with subscribers", err)
		return
	}
	dispatch(MsgChan, configMessage{msgPtr: bytes.NewBuffer(b), msgType: subscriber, name: subscriberCopy.UeId, msgOp: msgOp}, d)
}

// dispatch queues a message for SendMessage, which reports to d, if not nil, how it went.
func dispatch(configMsgChan chan configMessage, msg configMessage, d *delivery) {
	if d != nil {
		d.wg.Add(1)
		msg.delivery = d
	}
	configMsgChan <- msg
}

func splitNumericSuffix(value string) (string, uint64, int, error) {
	index := len(value)
	for index > 0 && value[index-1] >= '0' && value[index-1] <= '9' {
		index--
	}
	if index == len(value) {
		return "", 0, 0, fmt.Errorf("missing numeric suffix")
	}

	number, err := strconv.ParseUint(value[index:], 10, 64)
	if err != nil {
		return "", 0, 0, err
	}
	return value[:index], number, len(value) - index, nil
}

func dispatchGroup(configMsgChan chan configMessage, group *factory.DevGroup, msgOp int, d *delivery) {
	groupCopy := *group
	group = &groupCopy
	if msgOp != delete_op && (group.ImsiStart != "" || group.ImsiEnd != "") {
		if group.ImsiStart == "" || group.ImsiEnd == "" {
			logger.SimappLog.Errorf("incomplete IMSI range %q-%q for group %s (both imsi-start and imsi-end are required)", group.ImsiStart, group.ImsiEnd, group.Name)
			return
		}
		start, startErr := strconv.ParseUint(group.ImsiStart, 10, 64)
		end, endErr := strconv.ParseUint(group.ImsiEnd, 10, 64)
		if startErr != nil || endErr != nil || start > end {
			logger.SimappLog.Errorf("invalid IMSI range %q-%q for group %s", group.ImsiStart, group.ImsiEnd, group.Name)
			return
		}
		diff := end - start
		if diff == ^uint64(0) {
			logger.SimappLog.Errorf("IMSI range too large %q-%q for group %s", group.ImsiStart, group.ImsiEnd, group.Name)
			return
		}
		count := diff + 1
		if count > uint64(^uint(0)>>1) {
			logger.SimappLog.Errorf("IMSI range too large %q-%q for group %s", group.ImsiStart, group.ImsiEnd, group.Name)
			return
		}
		group.Imsis = make([]string, 0, int(count))
		for imsi := start; ; imsi++ {
			group.Imsis = append(group.Imsis, fmt.Sprintf("%015d", imsi))
			if imsi == end {
				break
			}
		}
	}
	if msgOp != delete_op && (group.MsisdnStart != "" || group.MsisdnEnd != "") {
		if group.MsisdnStart == "" || group.MsisdnEnd == "" {
			logger.SimappLog.Errorf("incomplete MSISDN range %q-%q for group %s (both msisdn-start and msisdn-end are required)", group.MsisdnStart, group.MsisdnEnd, group.Name)
			return
		}
		prefix, start, width, startErr := splitNumericSuffix(group.MsisdnStart)
		endPrefix, end, endWidth, endErr := splitNumericSuffix(group.MsisdnEnd)
		if startErr != nil || endErr != nil || prefix != endPrefix || width != endWidth || start > end {
			logger.SimappLog.Errorf("invalid MSISDN range %q-%q for group %s", group.MsisdnStart, group.MsisdnEnd, group.Name)
			return
		}
		diff := end - start
		if diff == ^uint64(0) {
			logger.SimappLog.Errorf("MSISDN range too large %q-%q for group %s", group.MsisdnStart, group.MsisdnEnd, group.Name)
			return
		}
		count := diff + 1
		if count > uint64(^uint(0)>>1) {
			logger.SimappLog.Errorf("MSISDN range too large %q-%q for group %s", group.MsisdnStart, group.MsisdnEnd, group.Name)
			return
		}

		group.Msisdns = make([]string, 0, int(count))
		for msisdn := start; ; msisdn++ {
			group.Msisdns = append(group.Msisdns, fmt.Sprintf("%s%0*d", prefix, width, msisdn))
			if msisdn == end {
				break
			}
		}
	}
	logger.SimappLog.Infoln("group name", group.Name)
	logger.SimappLog.Infoln("site name", group.SiteInfo)
	logger.SimappLog.Infoln("imsis", group.Imsis)
	for _, imsi := range group.Imsis {
		logger.SimappLog.Debugln("imsi", imsi)
	}
	logger.SimappLog.Infoln("IpDomainName", group.IpDomainName)
	// Check if IpDomains is nil or not
	if group.IpDomains != nil {
		for _, ipDomain := range group.IpDomains {
			logger.SimappLog.Infoln("  IpDomain Dnn:", ipDomain.Dnn)
			logger.SimappLog.Infoln("  IpDomain Dns Primary:", ipDomain.DnsPrimary)
			logger.SimappLog.Infoln("  IpDomain Pcscf Primary:", ipDomain.PcscfPrimary)
			logger.SimappLog.Infoln("  IpDomain Mtu:", ipDomain.Mtu)
			logger.SimappLog.Infoln("  IpDomain UePool:", ipDomain.UePool)

			// Check if UeDnnQos field is populated
			if ipDomain.UeDnnQos != nil {
				logger.SimappLog.Infoln("  UeDnnQos:", ipDomain.UeDnnQos)
			} else {
				logger.SimappLog.Warnln("  UeDnnQos is nil")
			}
		}
	} else {
		logger.SimappLog.Warnln("  IpDomains is nil")
	}
	b, err := json.Marshal(group)
	if err != nil {
		logger.SimappLog.Errorln("error in marshal", err)
		return
	}
	reqMsgBody := bytes.NewBuffer(b)
	var msg configMessage
	msg.msgPtr = reqMsgBody
	msg.msgType = device_group
	msg.name = group.Name
	msg.msgOp = msgOp
	dispatch(configMsgChan, msg, d)
}

func dispatchNetworkSlice(configMsgChan chan configMessage, slice *factory.NetworkSlice, msgOp int, d *delivery) {
	logger.SimappLog.Infoln("slice name:", slice.Name)
	if slice.SliceId != nil {
		logger.SimappLog.Infof("slice sst %v, sd %v", slice.SliceId.Sst, slice.SliceId.Sd)
	} else {
		logger.SimappLog.Warnln("slice id is nil")
	}
	logger.SimappLog.Infof("slice site info: %+v", slice.SiteInfo)
	if site := slice.SiteInfo; site != nil {
		logger.SimappLog.Infoln("slice site name", site.SiteName)
		logger.SimappLog.Infoln("slice gNB", len(site.Gnb))
		for i, gnb := range site.Gnb {
			logger.SimappLog.Infof("slice gNB[%v] = %s, tac: %d", i, gnb.Name, gnb.Tac)
		}
		logger.SimappLog.Infof("slice Plmn %+v", site.Plmn)
		logger.SimappLog.Infof("slice Upf %+v", site.Upf)
	} else {
		logger.SimappLog.Warnln("slice site info is nil")
	}

	logger.SimappLog.Infoln("slice device groups", slice.DevGroups)
	for _, devGroup := range slice.DevGroups {
		logger.SimappLog.Infoln("attached device group", devGroup)
	}

	b, err := json.Marshal(slice)
	if err != nil {
		logger.SimappLog.Errorln("error in marshal", err)
		return
	}
	reqMsgBody := bytes.NewBuffer(b)

	var msg configMessage
	msg.msgPtr = reqMsgBody
	msg.msgType = network_slice
	msg.name = slice.Name
	msg.msgOp = msgOp
	dispatch(configMsgChan, msg, d)
}
