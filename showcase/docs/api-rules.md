# Shop API rules

- Money is an integer number of paise in a field that ends in `Paise`. Never send rupees as a decimal.
- Times are UTC in ISO 8601 form and end in `Z`.
- An id that is missing gives status 400.
- An id that does not exist gives status 404.
