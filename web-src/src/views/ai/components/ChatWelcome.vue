<template>
  <div class="chat-welcome">
    <div class="welcome-inner">
      <h2 class="welcome-title">有什么可以帮你？</h2>
      <p class="welcome-sub">请直接输入需求，或把文件拖入输入框一起分析。</p>
    </div>
  </div>
</template>

<style scoped>
.chat-welcome {
  flex: 1;
  min-height: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 32px 0 48px;
  overflow-y: auto;
}

.welcome-inner {
  width: 100%;
  max-width: 640px;
  text-align: center;
}

.welcome-title {
  margin: 0 0 8px;
  font-size: 22px;
  font-weight: 600;
  color: var(--text-primary);
  letter-spacing: -0.2px;
}

.welcome-sub {
  margin: 0 0 24px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--text-tertiary);
}

@media (max-width: 640px) {
  .welcome-title {
    font-size: 20px;
  }
}
</style>
