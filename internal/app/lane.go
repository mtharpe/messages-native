package app

// The send lane runs outbox jobs (send, resend, delete, drain) one at a time
// in submission order, so the outbox order is the order the user typed
// (FIFO, ADR §11.5) and a drain never interleaves with a new send.

// goLane queues job on the lane, starting the lane worker if it is idle.
func (c *Controller) goLane(job func()) {
	c.mu.Lock()
	if c.closing {
		c.mu.Unlock()
		return
	}
	c.lane = append(c.lane, job)
	start := !c.laneRunning
	if start {
		c.laneRunning = true
		c.work.Add(1)
	}
	c.mu.Unlock()
	if start {
		go c.runLane()
	}
}

func (c *Controller) runLane() {
	defer c.work.Done()
	for {
		c.mu.Lock()
		if len(c.lane) == 0 {
			c.laneRunning = false
			c.mu.Unlock()
			return
		}
		job := c.lane[0]
		c.lane = c.lane[1:]
		c.mu.Unlock()
		job()
	}
}
