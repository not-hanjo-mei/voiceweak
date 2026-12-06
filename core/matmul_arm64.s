//go:build arm64 && !purego

#include "textflag.h"

// Reduces 4 float32x4 accumulators (VA, VB, VC, VD) for 4 output rows into one
// float32x4 [sum(VA), sum(VB), sum(VC), sum(VD)], adds to (DST), and stores
// with post-increment by 16 bytes.
#define REDUCE4_STORE(VA, VB, VC, VD, DST) \
	VFADDP VB.S4, VA.S4, VA.S4; \
	VFADDP VD.S4, VC.S4, VC.S4; \
	VFADDP VC.S4, VA.S4, VA.S4; \
	VLD1   (DST), [V24.S4]; \
	VFADD  V24.S4, VA.S4, VA.S4; \
	VST1.P [VA.S4], 16(DST)

// Reduces 1 float32x4 accumulator (VA) into lane 0, adds to (DST), stores with +4.
#define REDUCE1_STORE(VA, FA, DST) \
	VFADDP  VA.S4, VA.S4, VA.S4; \
	VFADDP  VA.S4, VA.S4, VA.S4; \
	FMOVS   (DST), F24; \
	FADDS   F24, FA, FA; \
	FMOVS.P FA, 4(DST)

// func addMatMulF32Tile4NEON(dst, x, w *float32, out, inp int)
// 4 timesteps x 4 output rows = 16 NEON V.S4 accumulators (64 floats in flight).
TEXT ·addMatMulF32Tile4NEON(SB), NOSPLIT, $0-40
	MOVD dst+0(FP), R0
	MOVD x+8(FP), R1
	MOVD w+16(FP), R2
	MOVD out+24(FP), R3
	MOVD inp+32(FP), R4

	LSL  $2, R3, R9     // dstStride = out * 4
	ADD  R9, R0, R5     // dst1
	ADD  R9, R5, R6     // dst2
	ADD  R9, R6, R7     // dst3

	LSL  $2, R4, R8     // rowStride = inp * 4
	ADD  R8, R1, R19    // x1
	ADD  R8, R19, R20   // x2
	ADD  R8, R20, R21   // x3

n4_row4:
	CMP  $4, R3
	BLT  n4_row1

	// Reset 16 accumulators V0..V15 (t0: V0..V3, t1: V4..V7, t2: V8..V11, t3: V12..V15).
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	VEOR V4.B16, V4.B16, V4.B16
	VEOR V5.B16, V5.B16, V5.B16
	VEOR V6.B16, V6.B16, V6.B16
	VEOR V7.B16, V7.B16, V7.B16
	VEOR V8.B16, V8.B16, V8.B16
	VEOR V9.B16, V9.B16, V9.B16
	VEOR V10.B16, V10.B16, V10.B16
	VEOR V11.B16, V11.B16, V11.B16
	VEOR V12.B16, V12.B16, V12.B16
	VEOR V13.B16, V13.B16, V13.B16
	VEOR V14.B16, V14.B16, V14.B16
	VEOR V15.B16, V15.B16, V15.B16

	MOVD R1, R10
	MOVD R19, R11
	MOVD R20, R12
	MOVD R21, R13

	MOVD R2, R14
	ADD  R8, R14, R15
	ADD  R8, R15, R16
	ADD  R8, R16, R17

	MOVD R4, R9 // k = inp

n4_row4_vec:
	CMP  $4, R9
	BLT  n4_row4_tail

	VLD1.P 16(R10), [V16.S4]
	VLD1.P 16(R11), [V17.S4]
	VLD1.P 16(R12), [V18.S4]
	VLD1.P 16(R13), [V19.S4]
	VLD1.P 16(R14), [V20.S4]
	VLD1.P 16(R15), [V21.S4]
	VLD1.P 16(R16), [V22.S4]
	VLD1.P 16(R17), [V23.S4]

	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V16.S4, V21.S4, V1.S4
	VFMLA V16.S4, V22.S4, V2.S4
	VFMLA V16.S4, V23.S4, V3.S4

	VFMLA V17.S4, V20.S4, V4.S4
	VFMLA V17.S4, V21.S4, V5.S4
	VFMLA V17.S4, V22.S4, V6.S4
	VFMLA V17.S4, V23.S4, V7.S4

	VFMLA V18.S4, V20.S4, V8.S4
	VFMLA V18.S4, V21.S4, V9.S4
	VFMLA V18.S4, V22.S4, V10.S4
	VFMLA V18.S4, V23.S4, V11.S4

	VFMLA V19.S4, V20.S4, V12.S4
	VFMLA V19.S4, V21.S4, V13.S4
	VFMLA V19.S4, V22.S4, V14.S4
	VFMLA V19.S4, V23.S4, V15.S4

	SUB  $4, R9
	JMP  n4_row4_vec

n4_row4_tail:
	CBZ  R9, n4_row4_store
	FMOVS.P 4(R10), F16
	FMOVS.P 4(R11), F17
	FMOVS.P 4(R12), F18
	FMOVS.P 4(R13), F19
	FMOVS.P 4(R14), F20
	FMOVS.P 4(R15), F21
	FMOVS.P 4(R16), F22
	FMOVS.P 4(R17), F23

	// Scalar FMADDS writes low 32 bits and zeroes upper lanes, so first fold into
	// temporary registers or reduce via lane-0 before scalar loop — avoid zeroing
	// upper lanes by using vector element zero-padded FMOVS into V24..V27!
	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V16.S4, V21.S4, V1.S4
	VFMLA V16.S4, V22.S4, V2.S4
	VFMLA V16.S4, V23.S4, V3.S4

	VFMLA V17.S4, V20.S4, V4.S4
	VFMLA V17.S4, V21.S4, V5.S4
	VFMLA V17.S4, V22.S4, V6.S4
	VFMLA V17.S4, V23.S4, V7.S4

	VFMLA V18.S4, V20.S4, V8.S4
	VFMLA V18.S4, V21.S4, V9.S4
	VFMLA V18.S4, V22.S4, V10.S4
	VFMLA V18.S4, V23.S4, V11.S4

	VFMLA V19.S4, V20.S4, V12.S4
	VFMLA V19.S4, V21.S4, V13.S4
	VFMLA V19.S4, V22.S4, V14.S4
	VFMLA V19.S4, V23.S4, V15.S4

	SUB  $1, R9
	JMP  n4_row4_tail

n4_row4_store:
	REDUCE4_STORE(V0, V1, V2, V3, R0)
	REDUCE4_STORE(V4, V5, V6, V7, R5)
	REDUCE4_STORE(V8, V9, V10, V11, R6)
	REDUCE4_STORE(V12, V13, V14, V15, R7)

	MOVD R17, R2 // w += 4 * rowStride (R17 advanced to end of row 3)
	SUB  $4, R3
	JMP  n4_row4

n4_row1:
	CBZ  R3, n4_done
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16

	MOVD R1, R10
	MOVD R19, R11
	MOVD R20, R12
	MOVD R21, R13
	MOVD R2, R14
	MOVD R4, R9

n4_row1_vec:
	CMP  $4, R9
	BLT  n4_row1_tail
	VLD1.P 16(R10), [V16.S4]
	VLD1.P 16(R11), [V17.S4]
	VLD1.P 16(R12), [V18.S4]
	VLD1.P 16(R13), [V19.S4]
	VLD1.P 16(R14), [V20.S4]
	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V17.S4, V20.S4, V1.S4
	VFMLA V18.S4, V20.S4, V2.S4
	VFMLA V19.S4, V20.S4, V3.S4
	SUB  $4, R9
	JMP  n4_row1_vec

n4_row1_tail:
	CBZ  R9, n4_row1_store
	FMOVS.P 4(R10), F16
	FMOVS.P 4(R11), F17
	FMOVS.P 4(R12), F18
	FMOVS.P 4(R13), F19
	FMOVS.P 4(R14), F20
	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V17.S4, V20.S4, V1.S4
	VFMLA V18.S4, V20.S4, V2.S4
	VFMLA V19.S4, V20.S4, V3.S4
	SUB  $1, R9
	JMP  n4_row1_tail

n4_row1_store:
	REDUCE1_STORE(V0, F0, R0)
	REDUCE1_STORE(V1, F1, R5)
	REDUCE1_STORE(V2, F2, R6)
	REDUCE1_STORE(V3, F3, R7)
	MOVD R14, R2
	SUB  $1, R3
	JMP  n4_row1

n4_done:
	RET

// func addMatMulF32Tile1NEON(dst, x, w *float32, out, inp int)
TEXT ·addMatMulF32Tile1NEON(SB), NOSPLIT, $0-40
	MOVD dst+0(FP), R0
	MOVD x+8(FP), R1
	MOVD w+16(FP), R2
	MOVD out+24(FP), R3
	MOVD inp+32(FP), R4
	LSL  $2, R4, R8

n1_row4:
	CMP  $4, R3
	BLT  n1_row1
	VEOR V0.B16, V0.B16, V0.B16
	VEOR V1.B16, V1.B16, V1.B16
	VEOR V2.B16, V2.B16, V2.B16
	VEOR V3.B16, V3.B16, V3.B16
	MOVD R1, R10
	MOVD R2, R14
	ADD  R8, R14, R15
	ADD  R8, R15, R16
	ADD  R8, R16, R17
	MOVD R4, R9

n1_row4_vec:
	CMP  $4, R9
	BLT  n1_row4_tail
	VLD1.P 16(R10), [V16.S4]
	VLD1.P 16(R14), [V20.S4]
	VLD1.P 16(R15), [V21.S4]
	VLD1.P 16(R16), [V22.S4]
	VLD1.P 16(R17), [V23.S4]
	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V16.S4, V21.S4, V1.S4
	VFMLA V16.S4, V22.S4, V2.S4
	VFMLA V16.S4, V23.S4, V3.S4
	SUB  $4, R9
	JMP  n1_row4_vec

n1_row4_tail:
	CBZ  R9, n1_row4_store
	FMOVS.P 4(R10), F16
	FMOVS.P 4(R14), F20
	FMOVS.P 4(R15), F21
	FMOVS.P 4(R16), F22
	FMOVS.P 4(R17), F23
	VFMLA V16.S4, V20.S4, V0.S4
	VFMLA V16.S4, V21.S4, V1.S4
	VFMLA V16.S4, V22.S4, V2.S4
	VFMLA V16.S4, V23.S4, V3.S4
	SUB  $1, R9
	JMP  n1_row4_tail

n1_row4_store:
	REDUCE4_STORE(V0, V1, V2, V3, R0)
	MOVD R17, R2
	SUB  $4, R3
	JMP  n1_row4

n1_row1:
	CBZ  R3, n1_done
	VEOR V0.B16, V0.B16, V0.B16
	MOVD R1, R10
	MOVD R2, R14
	MOVD R4, R9

n1_row1_vec:
	CMP  $4, R9
	BLT  n1_row1_tail
	VLD1.P 16(R10), [V16.S4]
	VLD1.P 16(R14), [V20.S4]
	VFMLA V16.S4, V20.S4, V0.S4
	SUB  $4, R9
	JMP  n1_row1_vec

n1_row1_tail:
	CBZ  R9, n1_row1_store
	FMOVS.P 4(R10), F16
	FMOVS.P 4(R14), F20
	VFMLA V16.S4, V20.S4, V0.S4
	SUB  $1, R9
	JMP  n1_row1_tail

n1_row1_store:
	REDUCE1_STORE(V0, F0, R0)
	MOVD R14, R2
	SUB  $1, R3
	JMP  n1_row1

n1_done:
	RET

// SQRDMULH V5.8H, V4.8H, Vn.8H (raw A64 encoding: 0x6e60b485 | (m << 16))
// Exact bit-for-bit match to x86 VPMULHRSW: (2*a*b + 0x8000) >> 16, sat -32768*-32768 -> 32767.
// SADDW  V6.4S, V6.4S, V5.4H  -> 0x0e6510c6
// SADDW2 V7.4S, V7.4S, V5.8H  -> 0x4e6510e7

// func accVPMULHRSW4NEON(a0, a1, a2, a3 *int32, row *int16, x0, x1, x2, x3 int32, n int)
// Precondition: n > 0 && n % 8 == 0.
TEXT ·accVPMULHRSW4NEON(SB), NOSPLIT, $0-64
	MOVD a0+0(FP), R0
	MOVD a1+8(FP), R1
	MOVD a2+16(FP), R2
	MOVD a3+24(FP), R3
	MOVD row+32(FP), R4
	MOVW x0+40(FP), R5
	MOVW x1+44(FP), R6
	MOVW x2+48(FP), R7
	MOVW x3+52(FP), R8
	MOVD n+56(FP), R9

	VDUP R5, V0.H8
	VDUP R6, V1.H8
	VDUP R7, V2.H8
	VDUP R8, V3.H8

nh4_loop:
	VLD1.P 16(R4), [V4.H8]

	// t0: SQRDMULH V5.8H, V4.8H, V0.8H
	WORD $0x6e60b485
	VLD1 (R0), [V6.S4, V7.S4]
	WORD $0x0e6510c6 // SADDW  V6.4S, V6.4S, V5.4H
	WORD $0x4e6510e7 // SADDW2 V7.4S, V7.4S, V5.8H
	VST1.P [V6.S4, V7.S4], 32(R0)

	// t1: SQRDMULH V5.8H, V4.8H, V1.8H
	WORD $0x6e61b485
	VLD1 (R1), [V6.S4, V7.S4]
	WORD $0x0e6510c6
	WORD $0x4e6510e7
	VST1.P [V6.S4, V7.S4], 32(R1)

	// t2: SQRDMULH V5.8H, V4.8H, V2.8H
	WORD $0x6e62b485
	VLD1 (R2), [V6.S4, V7.S4]
	WORD $0x0e6510c6
	WORD $0x4e6510e7
	VST1.P [V6.S4, V7.S4], 32(R2)

	// t3: SQRDMULH V5.8H, V4.8H, V3.8H
	WORD $0x6e63b485
	VLD1 (R3), [V6.S4, V7.S4]
	WORD $0x0e6510c6
	WORD $0x4e6510e7
	VST1.P [V6.S4, V7.S4], 32(R3)

	SUBS $8, R9
	BGT  nh4_loop
	RET

// func accVPMULHRSW1NEON(acc *int32, row *int16, xq int32, n int)
// Precondition: n > 0 && n % 8 == 0.
TEXT ·accVPMULHRSW1NEON(SB), NOSPLIT, $0-32
	MOVD acc+0(FP), R0
	MOVD row+8(FP), R4
	MOVW xq+16(FP), R5
	MOVD n+24(FP), R9

	VDUP R5, V0.H8

nh1_loop:
	VLD1.P 16(R4), [V4.H8]
	WORD $0x6e60b485 // SQRDMULH V5.8H, V4.8H, V0.8H
	VLD1 (R0), [V6.S4, V7.S4]
	WORD $0x0e6510c6 // SADDW  V6.4S, V6.4S, V5.4H
	WORD $0x4e6510e7 // SADDW2 V7.4S, V7.4S, V5.8H
	VST1.P [V6.S4, V7.S4], 32(R0)

	SUBS $8, R9
	BGT  nh1_loop
	RET

// func accI8F32NEON(tmp *float32, row *int8, xv float32, n int)
// Precondition: n > 0 && n % 8 == 0.
TEXT ·accI8F32NEON(SB), NOSPLIT, $0-32
	MOVD  tmp+0(FP), R0
	MOVD  row+8(FP), R1
	MOVW  xv+16(FP), R2
	MOVD  n+24(FP), R3

	VDUP R2, V0.S4

ni8_loop:
	VLD1.P 8(R1), [V1.B8]
	WORD $0x0f08a421 // SXTL  V1.8H, V1.8B  (SSHLL V1.8H, V1.8B, #0)
	WORD $0x0f10a422 // SXTL  V2.4S, V1.4H  (SSHLL V2.4S, V1.4H, #0)
	WORD $0x4f10a423 // SXTL2 V3.4S, V1.8H  (SSHLL2 V3.4S, V1.8H, #0)
	VSCVTF V2.S4, V2.S4
	VSCVTF V3.S4, V3.S4
	VLD1 (R0), [V4.S4, V5.S4]
	VFMLA V0.S4, V2.S4, V4.S4
	VFMLA V0.S4, V3.S4, V5.S4
	VST1.P [V4.S4, V5.S4], 32(R0)

	SUBS $8, R3
	BGT  ni8_loop
	RET
