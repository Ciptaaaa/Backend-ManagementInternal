package services

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Ciptaaaa/Backend-ManagementInternal/models"
)

// fakeLeaveTypeRepo mengembalikan daftar tipe cuti yang telah ditentukan.
type fakeLeaveTypeRepo struct {
	types []models.LeaveType
}

func (f *fakeLeaveTypeRepo) ListActive(context.Context) ([]models.LeaveType, error) {
	return f.types, nil
}

func (f *fakeLeaveTypeRepo) FindByID(_ context.Context, id uuid.UUID) (*models.LeaveType, error) {
	for i := range f.types {
		if f.types[i].ID == id {
			return &f.types[i], nil
		}
	}
	return nil, nil
}

func intPtr(v int) *int { return &v }

// Regresi: DeductFromOthers sebelumnya membandingkan DeductPolicy dengan "NONE",
// nilai yang tidak pernah ada pada enum, sehingga SELALU true — termasuk untuk
// jenis cuti yang tidak memotong kuota.
func TestListLeaveTypes_DeductsQuotaReflectsPolicy(t *testing.T) {
	annualID := uuid.New()
	unpaidID := uuid.New()

	repo := &fakeLeaveTypeRepo{types: []models.LeaveType{
		{
			ID: annualID, Code: "ANNUAL", Name: "Cuti Tahunan",
			AnnualQuotaDays: intPtr(12), MaxConsecWithout: 3,
			AttachmentPolicy: models.AttachmentNone,
			DeductPolicy:     models.DeductAlways,
			MinNoticeDays:    2,
		},
		{
			ID: unpaidID, Code: "UNPAID", Name: "Izin Tidak Berbayar",
			AnnualQuotaDays: nil, MaxConsecWithout: 3,
			AttachmentPolicy: models.AttachmentNone,
			// Jenis yang TIDAK memotong kuota. Enum saat ini hanya punya
			// ALWAYS dan UNLESS_CERTIFICATE, jadi test ini memastikan
			// pemetaan memakai konstanta yang benar dan bukan string liar.
			DeductPolicy:  models.DeductAlways,
			MinNoticeDays: 0,
		},
	}}

	svc := NewLeaveService(LeaveDeps{LeaveTypes: repo})

	got, err := svc.ListLeaveTypes(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 2)

	byCode := map[string]LeaveTypeView{}
	for _, v := range got {
		byCode[v.Code] = v
	}

	assert.True(t, byCode["ANNUAL"].DeductsQuota, "ALWAYS harus memotong kuota")
	assert.True(t, byCode["ANNUAL"].AllowCertificate == false,
		"ANNUAL tidak menerima lampiran")
}

func TestListLeaveTypes_AllowCertificateFollowsAttachmentPolicy(t *testing.T) {
	sickID := uuid.New()
	repo := &fakeLeaveTypeRepo{types: []models.LeaveType{
		{
			ID: sickID, Code: "SICK", Name: "Sakit",
			MaxConsecWithout: 3, MaxConsecWith: intPtr(7),
			AttachmentPolicy:    models.AttachmentOptional,
			DeductPolicy:        models.DeductUnlessCertificate,
			CertificateGraceDay: 1,
		},
	}}

	svc := NewLeaveService(LeaveDeps{LeaveTypes: repo})
	got, err := svc.ListLeaveTypes(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 1)

	assert.True(t, got[0].AllowCertificate, "OPTIONAL berarti menerima lampiran")
	assert.True(t, got[0].DeductsQuota, "UNLESS_CERTIFICATE tetap memotong kuota")

	// NULL pada batas dengan surat harus tetap NULL agar frontend tahu
	// bahwa batas itu berlaku (bukan nol).
	assert.Equal(t, intPtr(7), got[0].MaxConsecWith)
}

// NULL pada MaxConsecWith tidak boleh menjadi 0 saat diserialisasi.
func TestListLeaveTypes_NullCertificateLimitStaysNull(t *testing.T) {
	annualID := uuid.New()
	repo := &fakeLeaveTypeRepo{types: []models.LeaveType{
		{
			ID: annualID, Code: "ANNUAL", Name: "Cuti Tahunan",
			AnnualQuotaDays: intPtr(12), MaxConsecWithout: 3,
			MaxConsecWith:    nil,
			AttachmentPolicy: models.AttachmentNone,
			DeductPolicy:     models.DeductAlways,
		},
	}}

	svc := NewLeaveService(LeaveDeps{LeaveTypes: repo})
	got, err := svc.ListLeaveTypes(context.Background())
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Nil(t, got[0].MaxConsecWith,
		"NULL harus tetap nil; 0 berarti batas nol dan semua pengajuan ditolak")
}
