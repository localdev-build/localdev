package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRingBufferCreation(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 10 {
		rb.Append(i)
	}
}

func TestRingBufferCreationWithOverflowShouldNotPanic(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 15 {
		rb.Append(i)
	}
}

func TestRingBufferIteratorIteratesThroughAllElements(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 10 {
		rb.Append(i + 1)
	}

	c := int(1)
	for el := range rb.All(DescendingOrder) {
		assert.Equal(t, c, el)
		c++
	}
}

func TestRingBufferIteratorIteratesThroughAllElementsLoopingBack(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 15 {
		rb.Append(i + 1)
	}

	c := int(1)
	for el := range rb.All(DescendingOrder) {
		assert.Equal(t, c, el)
		c = (c + 1) % 10
	}
}
