package email

// Locale templates (9 locales, new and unreviewed like other Velix
// strings). Each entry: subject, intro, code label, ignore line.
type tmpl struct{ subject, intro, codeLabel, ignore string }

var ignoreLine = map[string]string{
	"en":    "If you did not request this, ignore this email.",
	"fa":    "اگر این درخواست از شما نیست، این ایمیل را نادیده بگیرید.",
	"zh-CN": "如果这不是您的请求，请忽略此邮件。",
	"ar":    "إذا لم تطلب هذا، فتجاهل هذا البريد.",
	"tr":    "Bunu siz istemediyseniz bu e-postayı yok sayın.",
	"ru":    "Если вы не запрашивали это, проигнорируйте письмо.",
	"de":    "Wenn Sie dies nicht angefordert haben, ignorieren Sie diese E-Mail.",
	"vi":    "Nếu bạn không yêu cầu, hãy bỏ qua email này.",
	"ja":    "心当たりがない場合は、このメールを無視してください。",
}

var codeLabel = map[string]string{
	"en": "Code:", "fa": "کد:", "zh-CN": "验证码：", "ar": "الرمز:",
	"tr": "Kod:", "ru": "Код:", "de": "Code:", "vi": "Mã:", "ja": "コード：",
}

// subjects/intros per kind per locale: [subject, intro]
var copy_ = map[Kind]map[string][2]string{
	KindVerifyEmail: {
		"en":    {"Verify your Velix email", "Confirm this email address for your Velix account."},
		"fa":    {"ایمیل Velix خود را تأیید کنید", "این نشانی ایمیل را برای حساب Velix خود تأیید کنید."},
		"zh-CN": {"验证您的 Velix 邮箱", "请确认此邮箱地址用于您的 Velix 账户。"},
		"ar":    {"تحقق من بريد Velix", "أكّد عنوان البريد هذا لحساب Velix الخاص بك."},
		"tr":    {"Velix e-postanızı doğrulayın", "Velix hesabınız için bu e-posta adresini onaylayın."},
		"ru":    {"Подтвердите email Velix", "Подтвердите этот адрес для вашего аккаунта Velix."},
		"de":    {"Velix-E-Mail bestätigen", "Bestätigen Sie diese E-Mail-Adresse für Ihr Velix-Konto."},
		"vi":    {"Xác minh email Velix", "Xác nhận địa chỉ email này cho tài khoản Velix của bạn."},
		"ja":    {"Velix メール確認", "Velix アカウントのメールアドレスを確認してください。"},
	},
	KindPasswordReset: {
		"en":    {"Reset your Velix password", "Use this one-time code to reset your password. It expires soon."},
		"fa":    {"بازنشانی گذرواژه Velix", "از این کد یک‌بارمصرف برای بازنشانی گذرواژه استفاده کنید."},
		"zh-CN": {"重置 Velix 密码", "使用此一次性验证码重置密码，它很快过期。"},
		"ar":    {"إعادة تعيين كلمة مرور Velix", "استخدم هذا الرمز لمرة واحدة لإعادة تعيين كلمة المرور."},
		"tr":    {"Velix şifrenizi sıfırlayın", "Şifrenizi sıfırlamak için bu tek kullanımlık kodu kullanın."},
		"ru":    {"Сброс пароля Velix", "Используйте этот одноразовый код для сброса пароля."},
		"de":    {"Velix-Passwort zurücksetzen", "Verwenden Sie diesen Einmalcode zum Zurücksetzen."},
		"vi":    {"Đặt lại mật khẩu Velix", "Dùng mã dùng một lần này để đặt lại mật khẩu."},
		"ja":    {"Velix パスワード再設定", "このワンタイムコードでパスワードを再設定してください。"},
	},
	KindStaffInvite: {
		"en":    {"Velix staff invitation", "You were invited to a Velix staff account. Use this one-time code."},
		"fa":    {"دعوت‌نامه کارکنان Velix", "شما به حساب کارکنان Velix دعوت شده‌اید. از این کد استفاده کنید."},
		"zh-CN": {"Velix 员工邀请", "您被邀请加入 Velix 员工账户，请使用此一次性验证码。"},
		"ar":    {"دعوة موظفي Velix", "تمت دعوتك إلى حساب موظفين في Velix. استخدم هذا الرمز."},
		"tr":    {"Velix personel daveti", "Velix personel hesabına davet edildiniz. Bu kodu kullanın."},
		"ru":    {"Приглашение сотрудника Velix", "Вас пригласили в служебный аккаунт Velix. Используйте код."},
		"de":    {"Velix-Mitarbeitereinladung", "Sie wurden zu einem Velix-Mitarbeiterkonto eingeladen."},
		"vi":    {"Lời mời nhân viên Velix", "Bạn được mời vào tài khoản nhân viên Velix. Dùng mã này."},
		"ja":    {"Velix スタッフ招待", "Velix スタッフアカウントに招待されました。このコードを使ってください。"},
	},
	KindSecurityAlert: {
		"en":    {"Velix security alert", "A security event occurred on your Velix account."},
		"fa":    {"هشدار امنیتی Velix", "یک رویداد امنیتی در حساب Velix شما رخ داد."},
		"zh-CN": {"Velix 安全提醒", "您的 Velix 账户发生了一次安全事件。"},
		"ar":    {"تنبيه أمني من Velix", "حدثت واقعة أمنية في حساب Velix الخاص بك."},
		"tr":    {"Velix güvenlik uyarısı", "Velix hesabınızda bir güvenlik olayı gerçekleşti."},
		"ru":    {"Предупреждение безопасности Velix", "На вашем аккаунте Velix произошло событие безопасности."},
		"de":    {"Velix-Sicherheitswarnung", "Auf Ihrem Velix-Konto gab es ein Sicherheitsereignis."},
		"vi":    {"Cảnh báo bảo mật Velix", "Đã xảy ra sự kiện bảo mật trên tài khoản Velix của bạn."},
		"ja":    {"Velix セキュリティ警告", "Velix アカウントでセキュリティイベントが発生しました。"},
	},
	KindWithdrawalNotice: {
		"en":    {"Velix withdrawal update", "Your withdrawal status changed."},
		"fa":    {"به‌روزرسانی برداشت Velix", "وضعیت برداشت شما تغییر کرد."},
		"zh-CN": {"Velix 提现更新", "您的提现状态已变更。"},
		"ar":    {"تحديث سحب Velix", "تغيّرت حالة السحب الخاص بك."},
		"tr":    {"Velix çekim güncellemesi", "Çekim durumunuz değişti."},
		"ru":    {"Обновление вывода Velix", "Статус вашего вывода изменился."},
		"de":    {"Velix-Auszahlungsupdate", "Der Status Ihrer Auszahlung hat sich geändert."},
		"vi":    {"Cập nhật rút tiền Velix", "Trạng thái rút tiền của bạn đã thay đổi."},
		"ja":    {"Velix 出金更新", "出金ステータスが変更されました。"},
	},
	KindDepositNotice: {
		"en":    {"Velix deposit update", "Your deposit was credited."},
		"fa":    {"به‌روزرسانی واریز Velix", "واریز شما ثبت شد."},
		"zh-CN": {"Velix 充值更新", "您的充值已入账。"},
		"ar":    {"تحديث إيداع Velix", "تم قيد إيداعك."},
		"tr":    {"Velix yatırma güncellemesi", "Yatırmanız hesabınıza geçti."},
		"ru":    {"Обновление депозита Velix", "Ваш депозит зачислен."},
		"de":    {"Velix-Einzahlungsupdate", "Ihre Einzahlung wurde gutgeschrieben."},
		"vi":    {"Cập nhật nạp tiền Velix", "Khoản nạp của bạn đã được ghi có."},
		"ja":    {"Velix 入金更新", "入金が反映されました。"},
	},
	KindTicketReply: {
		"en":    {"Velix support reply", "Support replied to your ticket."},
		"fa":    {"پاسخ پشتیبانی Velix", "پشتیبانی به تیکت شما پاسخ داد."},
		"zh-CN": {"Velix 支持回复", "支持团队已回复您的工单。"},
		"ar":    {"رد دعم Velix", "ردّ الدعم على تذكرتك."},
		"tr":    {"Velix destek yanıtı", "Destek talebinize yanıt verildi."},
		"ru":    {"Ответ поддержки Velix", "Поддержка ответила на ваш запрос."},
		"de":    {"Velix-Supportantwort", "Der Support hat auf Ihr Ticket geantwortet."},
		"vi":    {"Phản hồi hỗ trợ Velix", "Hỗ trợ đã trả lời phiếu của bạn."},
		"ja":    {"Velix サポート返信", "サポートがチケットに返信しました。"},
	},
}

func templateFor(kind Kind, locale string) tmpl {
	m := copy_[kind]
	c, ok := m[locale]
	if !ok {
		c = m["en"]
		locale = "en"
	}
	return tmpl{subject: c[0], intro: c[1], codeLabel: codeLabel[locale], ignore: ignoreLine[locale]}
}
