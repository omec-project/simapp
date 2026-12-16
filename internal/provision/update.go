// SPDX-FileCopyrightText: 2021 Open Networking Foundation <info@opennetworking.org>
//
// SPDX-License-Identifier: Apache-2.0
//

package provision

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"sync"

	"github.com/fsnotify/fsnotify"
	"github.com/omec-project/simapp/internal/factory"
	"github.com/omec-project/simapp/internal/logger"
	"github.com/spf13/viper"
	"go.yaml.in/yaml/v4"
)

// subscriberRange returns the first and the last IMSI of an entry, and false if one is not a number.
func subscriberRange(subscriber *factory.Subscriber) (start, end int, ok bool) {
	start, err := strconv.Atoi(subscriber.UeIdStart)
	if err != nil {
		logger.SimappLog.Errorln("error in Atoi with UeIdStart", err)
		return 0, 0, false
	}
	end, err = strconv.Atoi(subscriber.UeIdEnd)
	if err != nil {
		logger.SimappLog.Errorln("error in Atoi with UeIdEnd", err)
		return 0, 0, false
	}
	return start, end, true
}

// subscribersByImsi maps every IMSI of the entries to its entry, the first one if several have it.
// A reload looks up each IMSI it has, so that has to be cheap with a large number of them.
func subscribersByImsi(subscribers []*factory.Subscriber) map[int]*factory.Subscriber {
	byImsi := make(map[int]*factory.Subscriber)
	for _, subscriber := range subscribers {
		start, end, ok := subscriberRange(subscriber)
		if !ok {
			continue
		}
		for imsi := start; imsi <= end; imsi++ {
			if _, found := byImsi[imsi]; !found {
				byImsi[imsi] = subscriber
			}
		}
	}
	return byImsi
}

// change is what the webui has to be told about an item.
type change[T any] struct {
	item T
	op   int
}

// provisioner brings the webui to the running config. Only one goroutine may use it at a time, and
// not while what startSending started is running.
type provisioner struct {
	// running is the config the webui has once the unsent changes are sent.
	running *factory.Configuration
	// The changes the webui has not accepted. They stay here when sending is interrupted or the
	// webui refuses them, and are sent with the next update.
	subscribers map[int]change[*factory.Subscriber]
	groups      map[string]change[*factory.DevGroup]
	slices      map[string]change[*factory.NetworkSlice]
}

// newProvisioner returns a provisioner for a webui that has the config running.
func newProvisioner(running *factory.Configuration) *provisioner {
	return &provisioner{
		running:     running,
		subscribers: make(map[int]change[*factory.Subscriber]),
		groups:      make(map[string]change[*factory.DevGroup]),
		slices:      make(map[string]change[*factory.NetworkSlice]),
	}
}

// mark records a change that has to be sent. What it does to the webui depends on the change that is
// still unsent: an addition is still one when the item is modified, and an item that comes back
// before it is deleted is deleted first, for nothing of the old one to stay.
func mark[K comparable, T any](unsent map[K]change[T], key K, item T, op int) {
	if earlier, found := unsent[key]; found && op != delete_op {
		switch earlier.op {
		case delete_op, replace_op:
			op = replace_op
		case add_op:
			op = add_op
		}
	}
	unsent[key] = change[T]{item: item, op: op}
}

// apply makes config the running one and marks what differs from the one before.
func (p *provisioner) apply(config *factory.Configuration) {
	p.applySubscribers(config.Subscriber)
	p.applyGroups(config.DevGroup)
	p.applyNetworkSlices(config.NetworkSlice)
	p.running = config
}

func (p *provisioner) applySubscribers(subscribers []*factory.Subscriber) {
	logger.SimappLog.Infoln("number of subscriber ranges", len(subscribers))
	for _, subscriber := range subscribers {
		logger.SimappLog.Infof("subscribers: UeIdStart: %s, UeIdEnd: %s, PlmnId: %s, SequenceNumber: %s",
			subscriber.UeIdStart, subscriber.UeIdEnd, subscriber.PlmnId, subscriber.SequenceNumber)
	}
	oldImsis := subscribersByImsi(p.running.Subscriber)
	newImsis := subscribersByImsi(subscribers)
	for imsi, subscriber := range newImsis {
		existing, found := oldImsis[imsi]
		if !found {
			mark(p.subscribers, imsi, subscriber, add_op)
			continue
		}
		if _, unsent := p.subscribers[imsi]; unsent {
			mark(p.subscribers, imsi, subscriber, modify_op)
		} else if compareSubscriber(subscriber, existing) {
			logger.SimappLog.Warnln("subscriber provision not support modify yet")
		}
	}
	// delete all the existing subscribers not show up in new config.
	for imsi, subscriber := range oldImsis {
		if _, found := newImsis[imsi]; !found {
			logger.SimappLog.Infoln("going to delete subscriber:", imsi)
			mark(p.subscribers, imsi, subscriber, delete_op)
		}
	}
}

// hasUnsentSubscriber tells if the webui has yet to accept a subscriber of the group.
func (p *provisioner) hasUnsentSubscriber(group *factory.DevGroup) bool {
	if group.ImsiStart != "" || group.ImsiEnd != "" {
		start, startErr := strconv.Atoi(group.ImsiStart)
		end, endErr := strconv.Atoi(group.ImsiEnd)
		if startErr != nil || endErr != nil {
			return false // dispatchGroup refuses the group
		}
		for imsi, c := range p.subscribers {
			if c.op != delete_op && imsi >= start && imsi <= end {
				return true
			}
		}
		return false
	}
	return slices.ContainsFunc(group.Imsis, func(s string) bool {
		imsi, err := strconv.Atoi(s)
		if err != nil {
			return false
		}
		c, unsent := p.subscribers[imsi]
		return unsent && c.op != delete_op
	})
}

// applyGroups comes after applySubscribers: a group is sent again when one of its subscribers is,
// since the webui builds the policy data of a subscriber when it gets the group and not when it gets
// the subscriber.
func (p *provisioner) applyGroups(groups []*factory.DevGroup) {
	logger.SimappLog.Infoln("number of device groups", len(groups))
	oldGroups := make(map[string]*factory.DevGroup)
	for _, group := range p.running.DevGroup {
		oldGroups[group.Name] = group
	}
	for _, group := range groups {
		groupOld, found := oldGroups[group.Name]
		_, unsent := p.groups[group.Name]
		switch {
		case !found:
			logger.SimappLog.Infoln("new group config", group.Name)
			mark(p.groups, group.Name, group, add_op)
		case unsent || p.hasUnsentSubscriber(group) || compareGroup(group, groupOld):
			logger.SimappLog.Infoln("updated group config", group.Name)
			mark(p.groups, group.Name, group, modify_op)
		default:
			logger.SimappLog.Infoln("config not updated for group", group.Name)
		}
	}
	for _, group := range p.running.DevGroup {
		if !slices.ContainsFunc(groups, func(g *factory.DevGroup) bool { return g.Name == group.Name }) {
			logger.SimappLog.Infoln("group deleted", group.Name)
			mark(p.groups, group.Name, group, delete_op)
		}
	}
}

// applyNetworkSlices comes after applyGroups: a slice is sent again when one of its groups is.
func (p *provisioner) applyNetworkSlices(networkSlices []*factory.NetworkSlice) {
	logger.SimappLog.Infoln("number of network slices", len(networkSlices))
	oldSlices := make(map[string]*factory.NetworkSlice)
	for _, slice := range p.running.NetworkSlice {
		oldSlices[slice.Name] = slice
	}
	groupUnsent := func(name string) bool {
		_, unsent := p.groups[name]
		return unsent
	}
	for _, slice := range networkSlices {
		sliceOld, found := oldSlices[slice.Name]
		_, unsent := p.slices[slice.Name]
		switch {
		case !found:
			logger.SimappLog.Infoln("new slice config", slice.Name)
			mark(p.slices, slice.Name, slice, add_op)
		case unsent || slices.ContainsFunc(sliceOld.DevGroups, groupUnsent) || compareNetworkSlice(slice, sliceOld):
			logger.SimappLog.Infoln("updated slice config", slice.Name)
			mark(p.slices, slice.Name, slice, modify_op)
		default:
			logger.SimappLog.Infoln("config not updated for slice", slice.Name)
		}
	}
	for _, slice := range p.running.NetworkSlice {
		if !slices.ContainsFunc(networkSlices, func(s *factory.NetworkSlice) bool { return s.Name == slice.Name }) {
			logger.SimappLog.Infoln("slice deleted", slice.Name)
			mark(p.slices, slice.Name, slice, delete_op)
		}
	}
}

// synchronize marks all the device groups and network slices of the running config. Those with an
// unsent change keep it.
func (p *provisioner) synchronize() {
	for _, group := range p.running.DevGroup {
		if _, unsent := p.groups[group.Name]; !unsent {
			mark(p.groups, group.Name, group, add_op)
		}
	}
	for _, slice := range p.running.NetworkSlice {
		if _, unsent := p.slices[slice.Name]; !unsent {
			mark(p.slices, slice.Name, slice, add_op)
		}
	}
}

// send sends the unsent changes in strict order, subscribers, device groups and then network
// slices, and waits for each phase before it starts the next: the webui builds a slice's policy
// data from the groups and subscribers it holds at that moment, and without it UEs get
// REGISTRATION-REJECT.
//
// What the webui refuses does not hold up the rest, or one bad subscriber would keep the whole
// network from being configured. It stays unsent, and apply sends what depends on it again with it.
//
// A request that fails is retried until ctx is done. A request in flight is waited for even then,
// so that it cannot reach the webui after a newer one for the same item.
func (p *provisioner) send(ctx context.Context) error {
	sendPhase(ctx, p.subscribers, dispatchSubscriber)
	if ctx.Err() == nil {
		sendPhase(ctx, p.groups, func(_ string, group *factory.DevGroup, op int, d *delivery) {
			dispatchGroup(MsgChan, group, op, d)
		})
	}
	if ctx.Err() == nil {
		sendPhase(ctx, p.slices, func(_ string, slice *factory.NetworkSlice, op int, d *delivery) {
			dispatchNetworkSlice(MsgChan, slice, op, d)
		})
	}
	if unsent := len(p.subscribers) + len(p.groups) + len(p.slices); unsent > 0 {
		return fmt.Errorf("%d changes not accepted by the webui, they are sent again with the next update", unsent)
	}
	return nil
}

// sendPhase dispatches the unsent changes and waits for them. It removes the accepted ones.
func sendPhase[K cmp.Ordered, T any](
	ctx context.Context, unsent map[K]change[T], dispatch func(key K, item T, op int, d *delivery),
) {
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, key := range slices.Sorted(maps.Keys(unsent)) {
		if ctx.Err() != nil {
			break
		}
		mu.Lock()
		c := unsent[key]
		mu.Unlock()
		dispatch(key, c.item, c.op, &delivery{ctx: ctx, wg: &wg, accepted: func() {
			mu.Lock()
			defer mu.Unlock()
			delete(unsent, key)
		}})
	}
	wg.Wait()
}

// startSending sends the unsent changes in the background. The function it returns interrupts
// that and waits for it to end.
func (p *provisioner) startSending(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := p.send(ctx); err != nil {
			logger.SimappLog.Errorln("error in sending configuration:", err)
		} else {
			logger.SimappLog.Infoln("successfully sent configuration")
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}

func readConfig(f string) (*factory.Configuration, error) {
	content, err := os.ReadFile(f)
	if err != nil {
		return nil, err
	}
	config := factory.Config{}
	if err := yaml.Unmarshal(content, &config); err != nil {
		return nil, err
	}
	if config.Configuration == nil {
		return nil, errors.New("no configuration in the file")
	}
	return config.Configuration, nil
}

// notify leaves a signal in a channel with room for one, if there is none yet.
func notify(signal chan struct{}) {
	select {
	case signal <- struct{}{}:
	default:
	}
}

var syncRequested = make(chan struct{}, 1)

// Synchronize asks Run to send all the device groups and network slices again. It does not wait
// for that.
func Synchronize() { notify(syncRequested) }

// Run provisions the webui with the config file SIMApp was started with, and then sends the
// changes of the file as they happen, until ctx is done. All that is sent goes through here, one
// update at a time. An update does not wait for the one before to be accepted, which can take
// forever: it interrupts it, and sends what that left unsent too.
//
// On Kubernetes the file has to be the one in the ConfigMap's volume: a copy does not change when
// the ConfigMap does.
func Run(ctx context.Context) {
	configFile := viper.ConfigFileUsed()
	configChanged := make(chan struct{}, 1)
	viper.OnConfigChange(func(e fsnotify.Event) {
		logger.SimappLog.Infoln("config file changed:", e.Name)
		notify(configChanged)
	})
	viper.WatchConfig()
	logger.SimappLog.Infoln("watching config file", configFile)

	// The file may have changed since it was loaded and before the watch.
	config, err := readConfig(configFile)
	if err != nil {
		logger.SimappLog.Errorln("error in loading configuration, using the one loaded at the start:", err)
		config = factory.SimappConfig.Configuration
	}
	p := newProvisioner(&factory.Configuration{})
	p.apply(config)
	for ctx.Err() == nil {
		stop := p.startSending(ctx)
		update := nextUpdate(ctx, configFile, configChanged)
		stop()
		update(p)
	}
}

// nextUpdate waits for something to do and returns it. A config file that cannot be loaded is
// skipped, so that it does not interrupt what is being sent.
func nextUpdate(ctx context.Context, configFile string, configChanged <-chan struct{}) func(*provisioner) {
	for {
		select {
		case <-ctx.Done():
			return func(*provisioner) {}
		case <-syncRequested:
			return (*provisioner).synchronize
		case <-configChanged:
			config, err := readConfig(configFile)
			if err != nil {
				logger.SimappLog.Errorln("error in loading updated configuration", err)
				continue
			}
			return func(p *provisioner) { p.apply(config) }
		}
	}
}
