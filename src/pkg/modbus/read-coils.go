package modbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"

	"github.com/jakerobb/modbus-eth-controller/pkg/util"
)

type CoilStates struct {
	Coils map[string]bool `json:"coils"`
}

type ReadCoils struct {
	MessageHeader *MessageHeader
	FunctionCode  byte
	StartAddress  uint16
	Quantity      uint16
}

func NewReadCoils(startAddress, quantity uint16) *ReadCoils {
	return &ReadCoils{
		FunctionCode: byte(ReadCoilsFunction),
		StartAddress: startAddress,
		Quantity:     quantity,
	}
}

func (w *ReadCoils) ToDataBytes() util.HexBytes {
	msg := make([]byte, 5)
	msg[0] = w.FunctionCode
	binary.BigEndian.PutUint16(msg[1:], w.StartAddress)
	binary.BigEndian.PutUint16(msg[3:], w.Quantity)
	return msg
}

func (w *ReadCoils) ValidateResponse(msg *Message, response *Response) error {
	responseData := response.Data

	validationErrors := make([]error, 0)
	if response.MessageHeader.TransactionID != msg.Header.TransactionID {
		validationErrors = append(validationErrors, fmt.Errorf("response transaction ID %x does not match request transaction ID %x", response.MessageHeader.TransactionID, msg.Header.TransactionID))
	}
	// The data is the function code, the number of bytes of coil states, then the
	// coil states themselves, eight to a byte.
	if len(responseData) < 2 {
		validationErrors = append(validationErrors, fmt.Errorf("response data length is %d, expected at least 2", len(responseData)))
		return errors.Join(validationErrors...)
	}
	if err := validateFunctionCode(responseData[0], ReadCoilsFunction); err != nil {
		validationErrors = append(validationErrors, err)
	}
	byteCount := int(responseData[1])
	if expected := (int(w.Quantity) + 7) / 8; byteCount != expected {
		validationErrors = append(validationErrors, fmt.Errorf("response byte count is %d, expected %d for %d coils", byteCount, expected, w.Quantity))
	}
	if len(responseData) != 2+byteCount {
		validationErrors = append(validationErrors, fmt.Errorf("response data length is %d, expected %d for a byte count of %d", len(responseData), 2+byteCount, byteCount))
	}

	if len(validationErrors) == 0 {
		return nil
	}
	return errors.Join(validationErrors...)
}

func (w *ReadCoils) ParseResponse(response *Response) (interface{}, error) {
	result := make(map[string]bool)
	responseData := response.Data

	for i := 0; i < int(w.Quantity); i++ {
		byteIndex := 2 + (i / 8)
		bitIndex := i % 8
		result[strconv.Itoa(i+1)] = (responseData[byteIndex] & (1 << bitIndex)) != 0
	}
	return &CoilStates{
		Coils: result,
	}, nil
}
