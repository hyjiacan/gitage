<template>
  <div class="page-container">
    <div class="notfound">
      <div class="code">404</div>
      <h1 class="page-title">页面不存在</h1>
      <p class="page-subtitle">请求的页面或项目分支不存在，可能已被删除或地址有误。</p>
      <div class="actions">
        <router-link class="el-button" to="/">返回首页</router-link>
        <router-link class="el-button" to="/projects/">浏览项目</router-link>
      </div>
    </div>
  </div>
</template>

<style scoped>
.notfound {
  padding: 64px 0;
  max-width: 520px;
}
.code {
  font-family: var(--font-mono);
  font-size: 14px;
  color: var(--text-faint);
  letter-spacing: 0.08em;
  margin-bottom: 8px;
}
.actions {
  display: flex;
  gap: 8px;
  margin-top: 16px;
}
</style>
