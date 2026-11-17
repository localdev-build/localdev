package store

import (
	"sync"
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

func TestRingBufferIteratorIteratesThroughAllElementsAscending(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 10 {
		rb.Append(i + 1)
	}

	c := int(1)
	for el := range rb.All(AscendingOrder) {
		assert.Equal(t, c, el)
		c++
	}
}

func TestRingBufferIteratorIteratesThroughAllElementsLoopingBackAscending(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 15 {
		rb.Append(i + 1)
	}

	c := int(6)
	for el := range rb.All(AscendingOrder) {
		assert.Equal(t, c, el)
		c++
	}
}

func TestRingBufferIteratorIteratesThroughAllElementsDescending(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 10 {
		rb.Append(i + 1)
	}

	c := int(10)
	for el := range rb.All(DescendingOrder) {
		assert.Equal(t, c, el)
		c--
	}
}

func TestRingBufferIteratorIteratesThroughAllElementsLoopingBackDescending(t *testing.T) {
	rb := NewRingBuffer[int](10)

	for i := range 15 {
		rb.Append(i + 1)
	}

	c := int(15)
	for el := range rb.All(DescendingOrder) {
		assert.Equal(t, c, el)
		c--
	}
}

func TestRingBufferConcurrentAccess(t *testing.T) {
	const (
		size       = 100
		writers    = 20
		writesEach = 500
		readers    = 20
	)

	rb := NewRingBuffer[int](size)

	var wg sync.WaitGroup
	wg.Add(writers + readers)

	for w := range writers {
		go func(base int) {
			defer wg.Done()
			for i := range writesEach {
				rb.Append(base*writesEach + i)
			}
		}(w)
	}

	for range readers {
		go func() {
			defer wg.Done()
			for range writesEach {
				count := rb.Count()
				assert.LessOrEqual(t, count, uint(size))

				seen := uint(0)
				for range rb.All(DescendingOrder) {
					seen++
				}
				assert.LessOrEqual(t, seen, uint(size))

				rb.Full()
			}
		}()
	}

	wg.Wait()

	assert.Equal(t, uint(size), rb.Count())
	assert.True(t, rb.Full())

	seen := uint(0)
	for range rb.All(AscendingOrder) {
		seen++
	}
	assert.Equal(t, uint(size), seen)
}

func TestRingBufferAppendReturnsOverwrittenElement(t *testing.T) {
	rb := NewRingBuffer[int](2)
	_, overwritten := rb.Append(1)
	assert.False(t, overwritten)
	rb.Append(2)
	oldest, overwritten := rb.Append(3)
	assert.True(t, overwritten)
	assert.Equal(t, 1, oldest)
	oldest, _ = rb.Append(4)
	assert.Equal(t, 2, oldest)
}

func TestRingBufferScan(t *testing.T) {
	rb := NewRingBuffer[int](3)
	var empty []int
	for el := range rb.Scan(DescendingOrder) {
		empty = append(empty, el)
	}
	assert.Empty(t, empty)

	for i := range 5 {
		rb.Append(i + 1)
	}
	var ascending, descending []int
	for el := range rb.Scan(AscendingOrder) {
		ascending = append(ascending, el)
	}
	for el := range rb.Scan(DescendingOrder) {
		descending = append(descending, el)
	}
	assert.Equal(t, []int{3, 4, 5}, ascending)
	assert.Equal(t, []int{5, 4, 3}, descending)

	for el := range rb.Scan(AscendingOrder) {
		assert.Equal(t, 3, el)
		break // stopping early must release the lock
	}
	rb.Append(6)
}
