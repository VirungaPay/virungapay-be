package media

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSignParamsStable(t *testing.T) {
	sig := signParams(map[string]string{
		"folder":    "virungapay/profiles/u1",
		"timestamp": "1700000000",
	}, "secret")
	require.Equal(t, signParams(map[string]string{
		"timestamp": "1700000000",
		"folder":    "virungapay/profiles/u1",
	}, "secret"), sig)
	require.Len(t, sig, 40)
}

func TestAllowedAvatarHost(t *testing.T) {
	require.True(t, AllowedAvatarHost(""))
	require.True(t, AllowedAvatarHost("https://res.cloudinary.com/demo/image/upload/v1/x.jpg"))
	require.False(t, AllowedAvatarHost("https://evil.example/x.jpg"))
	require.False(t, AllowedAvatarHost("http://res.cloudinary.com/x.jpg"))
}

func TestPurposeLimits(t *testing.T) {
	max, folder, err := purposeLimits(PurposeProfile)
	require.NoError(t, err)
	require.Equal(t, int64(MaxProfileBytes), max)
	require.Equal(t, "profiles", folder)

	max, folder, err = purposeLimits(PurposeExperience)
	require.NoError(t, err)
	require.Equal(t, int64(MaxExperienceBytes), max)
	require.Equal(t, "experiences", folder)

	_, _, err = purposeLimits("other")
	require.Error(t, err)
}

func TestNormalizeExperienceMedia(t *testing.T) {
	out, err := NormalizeExperienceMedia([]string{
		" https://cdn.example/a.jpg ",
		"",
		"https://cdn.example/b.jpg",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"https://cdn.example/a.jpg", "https://cdn.example/b.jpg"}, out)

	_, err = NormalizeExperienceMedia([]string{"not-a-url"})
	require.Error(t, err)

	six := make([]string, 6)
	for i := range six {
		six[i] = "https://cdn.example/" + string(rune('a'+i)) + ".jpg"
	}
	_, err = NormalizeExperienceMedia(six)
	require.Error(t, err)
}

func TestRequireExperienceMediaCount(t *testing.T) {
	require.Error(t, RequireExperienceMediaCount(nil))
	require.Error(t, RequireExperienceMediaCount([]string{}))
	require.NoError(t, RequireExperienceMediaCount([]string{"https://a"}))
	require.NoError(t, RequireExperienceMediaCount([]string{
		"https://a", "https://b", "https://c", "https://d", "https://e",
	}))
}

func TestConfigEnabled(t *testing.T) {
	require.False(t, Config{}.Enabled())
	require.True(t, Config{CloudName: "x", APIKey: "y", APISecret: "z"}.Enabled())
}

func TestUploadFileRejectsWhenNotConfigured(t *testing.T) {
	svc := NewService(NewClient(Config{}), Config{})
	_, err := svc.UploadFile(t.Context(), "u1", "tourist", PurposeProfile, "a.jpg", strings.NewReader("x"), 1, "image/jpeg")
	require.Error(t, err)
}

func TestUploadFileRejectsTooLarge(t *testing.T) {
	cfg := Config{CloudName: "c", APIKey: "k", APISecret: "s"}
	svc := NewService(NewClient(cfg), cfg)
	_, err := svc.UploadFile(t.Context(), "u1", "tourist", PurposeProfile, "a.jpg", strings.NewReader("x"), MaxProfileBytes+1, "image/jpeg")
	require.Error(t, err)
	_, err = svc.UploadFile(t.Context(), "u1", "guide", PurposeExperience, "a.jpg", strings.NewReader("x"), MaxExperienceBytes+1, "image/jpeg")
	require.Error(t, err)
}

func TestUploadFileRejectsMIME(t *testing.T) {
	cfg := Config{CloudName: "c", APIKey: "k", APISecret: "s"}
	svc := NewService(NewClient(cfg), cfg)
	_, err := svc.UploadFile(t.Context(), "u1", "tourist", PurposeProfile, "a.gif", strings.NewReader("x"), 10, "image/gif")
	require.Error(t, err)
}
