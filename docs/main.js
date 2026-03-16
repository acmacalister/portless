(function(){
  var theme = localStorage.getItem('theme');
  if (!theme) theme = window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  if (theme === 'dark') document.documentElement.classList.add('dark');
})();

function toggleTheme() {
  var d = document.documentElement;
  d.classList.toggle('dark');
  localStorage.setItem('theme', d.classList.contains('dark') ? 'dark' : 'light');
}

function toggleMobileNav() {
  document.getElementById('mobile-nav').classList.toggle('open');
}

function closeMobileNav() {
  document.getElementById('mobile-nav').classList.remove('open');
}
