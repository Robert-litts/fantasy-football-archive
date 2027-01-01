/** @type {import('tailwindcss').Config} */
module.exports = {
    content: [
      "./templates/**/*.templ",
      "./templates/**/*.go",
      "./templates/**/*.html",
      "./internal/static/**/*.html",
      "./internal/static/js/**/*.js",
      "./cmd/**/*.go",
      "./internal/**/*.go",
    ],
    theme: {
      extend: {},
    },
    plugins: [],
  }